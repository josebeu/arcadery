package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// An object of a JSON file that people and agents also edit: its keys stay in their order, so
// writing it back changes only what was changed. Values are *object, []any, string,
// json.Number, bool or nil.
type object struct {
	keys []string
	vals map[string]any
}

func (o *object) get(key string) any { return o.vals[key] }

func (o *object) text(key string) string { s, _ := o.vals[key].(string); return s }

func (o *object) set(key string, val any) {
	if o.vals == nil {
		o.vals = map[string]any{}
	}
	if _, has := o.vals[key]; !has {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = val
}

func (o *object) drop(key string) {
	delete(o.vals, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			return
		}
	}
}

func (o *object) objects(key string) []*object {
	list, _ := o.vals[key].([]any)
	var out []*object
	for _, x := range list {
		if x, ok := x.(*object); ok {
			out = append(out, x)
		}
	}
	return out
}

func parseOrdered(text []byte) (*object, error) {
	d := json.NewDecoder(bytes.NewReader(text))
	d.UseNumber()
	v, err := readValue(d)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("something follows the end of the file's object")
	}
	if o, ok := v.(*object); ok {
		return o, nil
	}
	return nil, fmt.Errorf("not a JSON object")
}

func readValue(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch t {
	case json.Delim('{'):
		o := &object{vals: map[string]any{}}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			val, err := readValue(d)
			if err != nil {
				return nil, err
			}
			o.set(key.(string), val)
		}
		_, err = d.Token()
		return o, err
	case json.Delim('['):
		list := []any{}
		for d.More() {
			val, err := readValue(d)
			if err != nil {
				return nil, err
			}
			list = append(list, val)
		}
		_, err = d.Token()
		return list, err
	}
	return t, nil
}

func (o *object) bytes() []byte {
	var b bytes.Buffer
	writeValue(&b, o, "")
	b.WriteByte('\n')
	return b.Bytes()
}

func writeValue(b *bytes.Buffer, v any, indent string) {
	in := indent + "  "
	switch v := v.(type) {
	case *object:
		if len(v.keys) == 0 {
			b.WriteString("{}")
			return
		}
		for i, k := range v.keys {
			b.WriteString(map[bool]string{true: "{\n", false: ",\n"}[i == 0] + in)
			writeValue(b, k, in)
			b.WriteString(": ")
			writeValue(b, v.vals[k], in)
		}
		b.WriteString("\n" + indent + "}")
	case []any:
		if len(v) == 0 {
			b.WriteString("[]")
			return
		}
		for i, x := range v {
			b.WriteString(map[bool]string{true: "[\n", false: ",\n"}[i == 0] + in)
			writeValue(b, x, in)
		}
		b.WriteString("\n" + indent + "]")
	default:
		var s strings.Builder
		e := json.NewEncoder(&s)
		e.SetEscapeHTML(false)
		e.Encode(v)
		b.WriteString(strings.TrimSuffix(s.String(), "\n"))
	}
}
