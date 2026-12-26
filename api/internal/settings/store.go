// Package settings resolves each AUTH_ setting from the environment, then
// the admin panel's saved value, then its default, and applies saved changes
// without a restart.
package settings

import (
	"context"
	"crypto/cipher"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/seal"
)

type Source int

const (
	SourceDefault Source = iota
	SourceEnv
	SourceSaved
)

type saved struct {
	value     string
	updatedAt time.Time
	// updatedBy is empty when the account that saved it was deleted.
	updatedBy string
	// lost is set for a secret that can't be decrypted.
	lost bool
}

type state struct {
	cfg   config.Config
	saved map[string]saved
}

type Store struct {
	pool *pgxpool.Pool
	env  config.Lookup
	// secrets encrypts the saved values that are secret, so that a copy of the
	// database doesn't have them.
	secrets cipher.AEAD
	// mu serializes Update so two saves can't each validate against a state
	// the other is about to replace.
	mu        sync.Mutex
	cur       atomic.Pointer[state]
	listeners []func(config.Config)
}

// Open loads the saved settings and parses the config they make with env.
func Open(ctx context.Context, pool *pgxpool.Pool, env config.Lookup) (*Store, error) {
	key, err := config.EncryptionKey(env)
	if err != nil {
		return nil, err
	}
	aead, err := seal.Cipher(key, "settings")
	if err != nil {
		return nil, err
	}
	s := &Store{pool: pool, env: env, secrets: aead}
	q := db.New(pool)
	if err := s.sealPlain(ctx, q); err != nil {
		return nil, err
	}
	rows, err := q.ListSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}
	vals := s.read(rows)
	cfg, err := config.Parse(s.lookup(vals), lost(vals)...)
	if err != nil {
		return nil, err
	}
	s.cur.Store(&state{cfg: cfg, saved: vals})
	return s, nil
}

// sealedPrefix marks an encrypted value.
const sealedPrefix = "sealed:"

func isSecret(key string) bool {
	def, ok := config.Find(key)
	return ok && def.Kind == config.KindSecret
}

// sealed is value as it's saved: encrypted if it's secret.
func (s *Store) sealed(key, value string) string {
	if !isSecret(key) || value == "" {
		return value
	}
	//nolint:gosec // the cipher makes its own random nonce
	return sealedPrefix + base64.StdEncoding.EncodeToString(s.secrets.Seal(nil, nil, []byte(value), []byte(key)))
}

func (s *Store) unsealed(key, value string) (string, error) {
	raw, ok := strings.CutPrefix(value, sealedPrefix)
	if !ok || !isSecret(key) {
		return value, nil
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", fmt.Errorf("decode: %w", err)
	}
	if b, err = s.secrets.Open(nil, nil, b, []byte(key)); err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(b), nil
}

// sealPlain encrypts secrets that were saved as they are.
func (s *Store) sealPlain(ctx context.Context, q *db.Queries) error {
	rows, err := q.ListSettings(ctx)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	for _, r := range rows {
		if !isSecret(r.Key) || r.Value == "" || strings.HasPrefix(r.Value, sealedPrefix) {
			continue
		}
		if err := q.SealSetting(ctx, db.SealSettingParams{Key: r.Key, Plain: r.Value, Sealed: s.sealed(r.Key, r.Value)}); err != nil {
			return fmt.Errorf("encrypt %s: %w", r.Key, err)
		}
	}
	return nil
}

func (s *Store) read(rows []db.ListSettingsRow) map[string]saved {
	vals := make(map[string]saved, len(rows))
	for _, r := range rows {
		value, err := s.unsealed(r.Key, r.Value)
		if err != nil {
			slog.Warn("couldn't read a saved setting, so it has to be set again; was AUTH_ENCRYPTION_KEY changed?", "key", r.Key, "err", err)
		}
		vals[r.Key] = saved{value: value, updatedAt: r.UpdatedAt.Time, updatedBy: r.UpdatedByName.String, lost: err != nil}
	}
	return vals
}

func lost(vals map[string]saved) []string {
	var keys []string
	for key, v := range vals {
		if v.lost {
			keys = append(keys, key)
		}
	}
	return keys
}

func (s *Store) lookup(vals map[string]saved) config.Lookup {
	return func(key string) (string, bool) {
		if v, ok := s.env(key); ok {
			return v, true
		}
		if def, _ := config.Find(key); def.EnvOnly {
			return "", false
		}
		v, ok := vals[key]
		return v.value, ok
	}
}

func (s *Store) Config() config.Config {
	return s.cur.Load().cfg
}

// OnChange calls fn with the current config and again after every Update.
// Register listeners before serving requests.
func (s *Store) OnChange(fn func(config.Config)) {
	s.listeners = append(s.listeners, fn)
	fn(s.Config())
}

// Entry is a setting as the admin panel shows it.
type Entry struct {
	config.Setting
	Source Source
	// Value is empty for secrets.
	Value     string
	IsSet     bool
	UpdatedAt time.Time
	UpdatedBy string
}

func (s *Store) List() []Entry {
	st := s.cur.Load()
	out := make([]Entry, len(config.Settings))
	for i, def := range config.Settings {
		e := Entry{Setting: def, Value: def.Default}
		if v, ok := s.env(def.Key); ok {
			e.Source, e.Value = SourceEnv, v
		} else if v, ok := st.saved[def.Key]; ok && !def.EnvOnly {
			e.Source, e.Value, e.UpdatedAt, e.UpdatedBy = SourceSaved, v.value, v.updatedAt, v.updatedBy
		}
		e.IsSet = e.Value != ""
		if def.Kind == config.KindSecret {
			e.Value = ""
		}
		out[i] = e
	}
	return out
}

// Change saves Value for Key, or drops the saved value when Reset is set.
type Change struct {
	Key   string
	Value string
	Reset bool
}

// Update validates the config the changes would make and applies them all or
// none. Errors about one setting are *config.FieldError.
func (s *Store) Update(ctx context.Context, by uuid.UUID, changes []Change) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	st := s.cur.Load()
	next := make(map[string]saved, len(st.saved)+len(changes))
	for k, v := range st.saved {
		next[k] = v
	}
	seen := map[string]bool{}
	for i, c := range changes {
		def, ok := config.Find(c.Key)
		if !ok {
			return fmt.Errorf("unknown setting %s", c.Key)
		}
		if seen[c.Key] {
			return fmt.Errorf("%s is changed twice", c.Key)
		}
		seen[c.Key] = true
		if def.EnvOnly {
			return &config.FieldError{Key: c.Key, Message: "can only be set in the environment"}
		}
		if _, ok := s.env(c.Key); ok {
			return &config.FieldError{Key: c.Key, Message: "is set in the environment, which takes precedence"}
		}
		if c.Reset {
			delete(next, c.Key)
			continue
		}
		changes[i].Value = strings.TrimSpace(c.Value)
		next[c.Key] = saved{value: changes[i].Value}
	}
	cfg, err := config.Parse(s.lookup(next), lost(next)...)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	for _, c := range changes {
		if c.Reset {
			err = q.DeleteSetting(ctx, c.Key)
		} else {
			err = q.UpsertSetting(ctx, db.UpsertSettingParams{Key: c.Key, Value: s.sealed(c.Key, c.Value), UpdatedBy: pgtype.UUID{Bytes: by, Valid: by != uuid.Nil}})
		}
		if err != nil {
			return fmt.Errorf("save %s: %w", c.Key, err)
		}
		if err := recordChange(ctx, q, st.saved, c); err != nil {
			return err
		}
	}
	rows, err := q.ListSettings(ctx)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	vals := s.read(rows)
	s.cur.Store(&state{cfg: cfg, saved: vals})
	for _, fn := range s.listeners {
		fn(cfg)
	}
	return nil
}

// recordChange audits the value the admin panel showed before and after.
// Secrets are only noted as changed.
func recordChange(ctx context.Context, q *db.Queries, before map[string]saved, c Change) error {
	def, _ := config.Find(c.Key)
	from, to := def.Default, def.Default
	if v, ok := before[c.Key]; ok {
		from = v.value
	}
	if !c.Reset {
		to = c.Value
	}
	if from == to {
		return nil
	}
	details := map[string]any{}
	if def.Kind != config.KindSecret {
		details = audit.Change(from, to)
	}
	if c.Reset {
		details["reset"] = true
	}
	return audit.Record(ctx, q, audit.Entry{
		Action:     audit.SettingUpdate,
		TargetType: audit.TargetSetting,
		TargetID:   c.Key,
		TargetName: def.Label,
		Details:    details,
	})
}
