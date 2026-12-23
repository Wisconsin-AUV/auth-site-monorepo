// Package field checks values whose type is picked while the server runs: the
// attributes admins make up, and the preferences apps send.
package field

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Type string

const (
	Text    Type = "text"
	Number  Type = "number"
	Boolean Type = "boolean"
	Choice  Type = "choice"
	// Date is a day, like 2027-05-10.
	Date Type = "date"
)

const maxText = 500

// Key is what apps look a value up by.
var Key = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

const KeyRule = "use up to 63 lowercase letters, digits, and underscores, starting with a letter"

// Spec is what a value has to be.
type Spec struct {
	Type Type
	// Choices are the values a Choice can have.
	Choices []string
}

// Clean checks a JSON value and returns it in the one form that is stored, so
// that equal values are stored the same.
func (s Spec) Clean(raw json.RawMessage) (json.RawMessage, error) {
	switch s.Type {
	case Number:
		var v *float64
		if err := json.Unmarshal(raw, &v); err != nil || v == nil {
			return nil, errors.New("must be a number")
		}
		return encode(*v)
	case Boolean:
		var v *bool
		if err := json.Unmarshal(raw, &v); err != nil || v == nil {
			return nil, errors.New("must be true or false")
		}
		return encode(*v)
	}
	var v *string
	if err := json.Unmarshal(raw, &v); err != nil || v == nil {
		return nil, errors.New("must be text")
	}
	text := strings.TrimSpace(*v)
	switch s.Type {
	case Choice:
		if !slices.Contains(s.Choices, text) {
			return nil, fmt.Errorf("must be one of %s", strings.Join(s.Choices, ", "))
		}
	case Date:
		if _, err := time.Parse(time.DateOnly, text); err != nil {
			return nil, errors.New("must be a date like 2027-05-10")
		}
	case Text:
		if text == "" || utf8.RuneCountInString(text) > maxText {
			return nil, fmt.Errorf("must be 1 to %d characters", maxText)
		}
		// Postgres can't store one in jsonb.
		if strings.ContainsRune(text, 0) {
			return nil, errors.New("can't have a null character")
		}
	default:
		return nil, fmt.Errorf("has an unknown type %q", s.Type)
	}
	return encode(text)
}

func encode(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode value: %w", err)
	}
	return b, nil
}

// Parse is Clean for a value typed into a form or a command.
func (s Spec) Parse(typed string) (json.RawMessage, error) {
	typed = strings.TrimSpace(typed)
	if s.Type == Number || s.Type == Boolean {
		return s.Clean(json.RawMessage(typed))
	}
	raw, err := encode(typed)
	if err != nil {
		return nil, err
	}
	return s.Clean(raw)
}

// Format writes a stored value the way Parse reads it.
func Format(value json.RawMessage) string {
	var v any
	if json.Unmarshal(value, &v) != nil {
		return ""
	}
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return string(value)
}
