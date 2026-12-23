// Package preference keeps the settings apps share, such as the theme, so that
// changing one in an app changes it in all of them. Apps send the ones they use,
// and every app with the same key gets the same value for a person.
package preference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/field"
)

const (
	maxPreferences = 50
	maxChoices     = 50
	maxLabel       = 100
)

type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Preference is one that an app uses.
type Preference struct {
	Key     string     `json:"key"`
	Label   string     `json:"label"`
	Type    field.Type `json:"type"`
	Choices []Choice   `json:"choices"`
	// Default is what the app gets for someone who hasn't picked, or null.
	Default json.RawMessage `json:"default"`
}

// Theme is a preference of every app, without them sending it.
var Theme = Preference{
	Key:     "theme",
	Label:   "Theme",
	Type:    field.Choice,
	Choices: []Choice{{"auto", "System preference"}, {"light", "Light"}, {"dark", "Dark"}},
	Default: json.RawMessage(`"auto"`),
}

func (p Preference) spec() field.Spec {
	s := field.Spec{Type: p.Type}
	for _, c := range p.Choices {
		s.Choices = append(s.Choices, c.Value)
	}
	return s
}

func isNull(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(raw, []byte("null"))
}

func (p Preference) equal(other Preference) bool {
	return p.Key == other.Key && p.Label == other.Label && p.Type == other.Type &&
		slices.Equal(p.Choices, other.Choices) && bytes.Equal(p.Default, other.Default)
}

func (p Preference) Proto() *authv1.Preference {
	out := &authv1.Preference{Key: p.Key, Label: p.Label, Type: p.Type.Proto()}
	for _, c := range p.Choices {
		out.Choices = append(out.Choices, &authv1.PreferenceChoice{Value: c.Value, Label: c.Label})
	}
	if !isNull(p.Default) {
		out.DefaultValue = field.Format(p.Default)
	}
	return out
}

// Clean checks the list an app sends.
func Clean(list []Preference) ([]Preference, error) {
	if len(list) > maxPreferences {
		return nil, fmt.Errorf("an app can have at most %d preferences", maxPreferences)
	}
	out := make([]Preference, len(list))
	seen := map[string]bool{}
	for i, p := range list {
		if !field.Key.MatchString(p.Key) {
			return nil, fmt.Errorf("%q can't be a preference's key: %s", p.Key, field.KeyRule)
		}
		if p.Key == Theme.Key {
			return nil, errors.New("the theme is built in, so every app already has it: leave it out")
		}
		if seen[p.Key] {
			return nil, fmt.Errorf("the preference %q is listed twice", p.Key)
		}
		seen[p.Key] = true
		p, err := p.clean()
		if err != nil {
			return nil, fmt.Errorf("the preference %q %w", p.Key, err)
		}
		out[i] = p
	}
	return out, nil
}

func cleanLabel(label string) (string, bool) {
	label = strings.TrimSpace(label)
	return label, label != "" && utf8.RuneCountInString(label) <= maxLabel && !strings.ContainsRune(label, 0)
}

func (p Preference) clean() (Preference, error) {
	var ok bool
	if p.Label, ok = cleanLabel(p.Label); !ok {
		return p, fmt.Errorf("needs a label of 1 to %d characters", maxLabel)
	}
	if !p.Type.Valid() {
		return p, errors.New("needs a type: text, number, boolean, choice, or date")
	}
	if (p.Type == field.Choice) != (len(p.Choices) > 0) {
		return p, errors.New("needs choices if it's a choice, and none if it isn't")
	}
	if len(p.Choices) > maxChoices {
		return p, fmt.Errorf("has over %d choices", maxChoices)
	}
	choices := make([]Choice, len(p.Choices))
	seen := map[string]bool{}
	for i, c := range p.Choices {
		value, ok := cleanLabel(c.Value)
		// Apps compare these to what they sent, so they can't be tidied up.
		if !ok || value != c.Value {
			return p, fmt.Errorf("has a choice whose value isn't 1 to %d characters without spaces around it", maxLabel)
		}
		if seen[c.Value] {
			return p, fmt.Errorf("has the choice %q twice", c.Value)
		}
		seen[c.Value] = true
		if c.Label, ok = cleanLabel(c.Label); !ok {
			return p, fmt.Errorf("needs a label of 1 to %d characters for the choice %q", maxLabel, c.Value)
		}
		choices[i] = c
	}
	p.Choices = choices
	if isNull(p.Default) {
		p.Default = json.RawMessage("null")
		return p, nil
	}
	value, err := p.spec().Clean(p.Default)
	if err != nil {
		return p, fmt.Errorf("has a bad default: it %w", err)
	}
	p.Default = value
	return p, nil
}

func fromRow(row db.AppPreference) (Preference, error) {
	p := Preference{Key: row.Key, Label: row.Label, Type: field.Type(row.Type), Default: row.DefaultValue}
	if err := json.Unmarshal(row.Choices, &p.Choices); err != nil {
		return p, fmt.Errorf("read the choices of %s: %w", row.Key, err)
	}
	// Postgres formats JSON its own way.
	if value, err := p.spec().Clean(p.Default); err == nil {
		p.Default = value
	}
	return p, nil
}

// List returns what an app sent, without the theme.
func List(ctx context.Context, q *db.Queries, appID uuid.UUID) ([]Preference, error) {
	rows, err := q.ListAppPreferences(ctx, appID)
	if err != nil {
		return nil, fmt.Errorf("list an app's preferences: %w", err)
	}
	out := make([]Preference, len(rows))
	for i, row := range rows {
		if out[i], err = fromRow(row); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ConflictError is when two apps have different ideas of what a key is.
type ConflictError struct {
	Key, App string
	Type     field.Type
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s already uses %q as a %s: use that type or another key", e.App, e.Key, e.Type)
}

// Change is what replacing an app's list did, by key.
type Change struct {
	From, To, Edited []string
}

// Replace makes list, which must be from Clean, the app's whole list. It returns
// nil if it already was. What people picked stays, even for one that's left out.
func Replace(ctx context.Context, q *db.Queries, appID uuid.UUID, list []Preference) (*Change, error) {
	if err := q.LockPreferences(ctx); err != nil {
		return nil, fmt.Errorf("lock preferences: %w", err)
	}
	before, err := List(ctx, q, appID)
	if err != nil {
		return nil, err
	}
	if slices.EqualFunc(before, list, Preference.equal) {
		return nil, nil //nolint:nilnil // documented
	}
	change := &Change{From: []string{}, To: []string{}}
	for _, p := range before {
		change.From = append(change.From, p.Key)
	}
	types := map[string]field.Type{}
	for _, p := range list {
		types[p.Key] = p.Type
		change.To = append(change.To, p.Key)
		if i := slices.Index(change.From, p.Key); i >= 0 && !before[i].equal(p) {
			change.Edited = append(change.Edited, p.Key)
		}
	}
	others, err := q.ListOtherPreferenceTypes(ctx, db.ListOtherPreferenceTypesParams{AppID: appID, Keys: change.To})
	if err != nil {
		return nil, fmt.Errorf("list other apps' preferences: %w", err)
	}
	for _, o := range others {
		if field.Type(o.Type) != types[o.Key] {
			return nil, &ConflictError{Key: o.Key, App: o.AppName, Type: field.Type(o.Type)}
		}
	}

	if err := q.DeleteAppPreferences(ctx, appID); err != nil {
		return nil, fmt.Errorf("delete old preferences: %w", err)
	}
	for i, p := range list {
		choices, err := json.Marshal(p.Choices)
		if err != nil {
			return nil, fmt.Errorf("encode choices: %w", err)
		}
		if err := q.AddAppPreference(ctx, db.AddAppPreferenceParams{
			AppID: appID, Key: p.Key, Label: p.Label, Type: string(p.Type), Choices: choices, DefaultValue: p.Default,
			Position: int32(i), //nolint:gosec // Clean limits how many there are
		}); err != nil {
			return nil, fmt.Errorf("save preference: %w", err)
		}
	}
	return change, nil
}

func picked(ctx context.Context, q *db.Queries, userID uuid.UUID) (map[string]json.RawMessage, error) {
	rows, err := q.ListUserPreferences(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list someone's preferences: %w", err)
	}
	out := make(map[string]json.RawMessage, len(rows))
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, nil
}

// Values returns what an app gets for someone: the theme and every preference it
// sent. What they picked can be something only another app offers, and then this
// app gets its own default.
func Values(ctx context.Context, q *db.Queries, appID, userID uuid.UUID) (map[string]json.RawMessage, error) {
	list, err := List(ctx, q, appID)
	if err != nil {
		return nil, err
	}
	values, err := picked(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(list)+1)
	for _, p := range append(list, Theme) {
		out[p.Key] = p.Default
		if value, err := p.spec().Clean(values[p.Key]); err == nil {
			out[p.Key] = value
		}
	}
	return out, nil
}

// InvalidError is a change that the app has to fix.
type InvalidError struct{ msg string }

func (e *InvalidError) Error() string { return e.msg }

// Save changes someone's values for an app, which can only change the ones it
// gets. A null goes back to the default.
func Save(ctx context.Context, pool *pgxpool.Pool, appID, userID uuid.UUID, changes map[string]json.RawMessage) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	list, err := List(ctx, q, appID)
	if err != nil {
		return err
	}
	list = append(list, Theme)
	for key := range changes {
		if !slices.ContainsFunc(list, func(p Preference) bool { return p.Key == key }) {
			return &InvalidError{fmt.Sprintf("the app hasn't sent a preference with the key %q", key)}
		}
	}
	// Always in the same order, so that two calls can't lock each other's rows.
	slices.SortFunc(list, func(a, b Preference) int { return strings.Compare(a.Key, b.Key) })
	for _, p := range list {
		raw, ok := changes[p.Key]
		if !ok {
			continue
		}
		if err := save(ctx, q, userID, p, raw); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func save(ctx context.Context, q *db.Queries, userID uuid.UUID, p Preference, raw json.RawMessage) error {
	if isNull(raw) {
		if err := q.ClearUserPreference(ctx, db.ClearUserPreferenceParams{UserID: userID, Key: p.Key}); err != nil {
			return fmt.Errorf("clear preference: %w", err)
		}
		return nil
	}
	value, err := p.spec().Clean(raw)
	if err != nil {
		return &InvalidError{fmt.Sprintf("%s %s", p.Key, err)}
	}
	if err := q.SetUserPreference(ctx, db.SetUserPreferenceParams{UserID: userID, Key: p.Key, Value: value}); err != nil {
		return fmt.Errorf("save preference: %w", err)
	}
	return nil
}
