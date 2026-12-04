// Package unknown keeps the members of a JSON object that a struct has no
// field for, so a value read from a file a newer agent-inbox wrote can be
// written back without losing what that build recorded.
package unknown

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// Fields are the members of a JSON object its struct does not declare,
// each kept as the exact JSON it was read as.
type Fields map[string]json.RawMessage

// Unmarshal decodes data into v, a pointer to a struct, and returns the
// members of data that v's struct declares no field for. v's type must not
// have an UnmarshalJSON of its own, or Unmarshal calls itself.
func Unmarshal(data []byte, v any) (Fields, error) {
	if err := json.Unmarshal(data, v); err != nil {
		return nil, err
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return nil, err
	}
	declared := map[string]bool{}
	addJSONNames(declared, reflect.TypeOf(v).Elem())
	var rest Fields
	for key, value := range members {
		if declared[key] {
			continue
		}
		if rest == nil {
			rest = Fields{}
		}
		rest[key] = value
	}
	return rest, nil
}

// Marshal encodes v, a struct, followed by the members of rest. v's type
// must not have a MarshalJSON of its own, or Marshal calls itself.
func Marshal(v any, rest Fields) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil || len(rest) == 0 {
		return data, err
	}
	var b bytes.Buffer
	b.Write(data[:len(data)-1])
	empty := len(data) == 2
	for _, key := range slices.Sorted(maps.Keys(rest)) {
		if !empty {
			b.WriteByte(',')
		}
		empty = false
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		b.Write(name)
		b.WriteByte(':')
		b.Write(rest[key])
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func addJSONNames(keys map[string]bool, t reflect.Type) {
	for f := range t.Fields() {
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			addJSONNames(keys, f.Type)
			continue
		}
		if !f.IsExported() {
			continue
		}
		keys[cmp.Or(name, f.Name)] = true
	}
}
