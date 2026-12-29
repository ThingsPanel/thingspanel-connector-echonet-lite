package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

func parseWireCommand(body []byte) (map[string]any, error) {
	if len(body) == 0 || len(body) > 4096 {
		return nil, errors.New("invalid command size")
	}
	d := json.NewDecoder(bytes.NewReader(body))
	// A strict object reader also rejects duplicate keys before decoding params.
	obj := map[string]any{}
	if e := decodeUniqueObject(d, obj); e != nil {
		return nil, e
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, errors.New("trailing command bytes")
	}
	if len(obj) != 2 {
		return nil, errors.New("invalid command shape")
	}
	if _, ok := obj["method"].(string); !ok {
		return nil, errors.New("invalid method")
	}
	if _, ok := obj["params"].(map[string]any); !ok {
		return nil, errors.New("invalid params")
	}
	return obj, nil
}
func decodeUniqueObject(d *json.Decoder, obj map[string]any) error {
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return errors.New("expected command object")
	}
	for d.More() {
		k, e := d.Token()
		if e != nil {
			return e
		}
		name, ok := k.(string)
		if !ok {
			return errors.New("invalid key")
		}
		if _, ok := obj[name]; ok {
			return errors.New("duplicate key")
		}
		if name == "params" {
			p := map[string]any{}
			if e := decodeUniqueObject(d, p); e != nil {
				return e
			}
			obj[name] = p
		} else {
			var x any
			if e := d.Decode(&x); e != nil {
				return e
			}
			switch x.(type) {
			case map[string]any, []any:
				return errors.New("unexpected nested argument")
			}
			obj[name] = x
		}
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') {
		return errors.New("invalid end")
	}
	return nil
}
