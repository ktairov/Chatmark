package provider

import (
	"bufio"
	"encoding"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
)

// joinedString avoids copying a base64 image just to prepend its data URL.
// MarshalJSON preserves compatibility with ordinary JSON consumers and tests.
type joinedString []string

func (s joinedString) MarshalJSON() ([]byte, error) { return json.Marshal(strings.Join(s, "")) }

func requestBody(payload any) io.ReadCloser {
	reader, writer := io.Pipe()
	go func() {
		buffer := bufio.NewWriterSize(writer, 32<<10)
		err := writeRequestJSON(buffer, reflect.ValueOf(payload), 0)
		if err == nil {
			err = buffer.Flush()
		}
		_ = writer.CloseWithError(err)
	}()
	return reader
}

// Provider payloads are trees of string-keyed maps, slices and JSON scalars.
// Encode each leaf separately, bounding scratch storage even for large strings.
// Custom marshalers (including preserved provider JSON) keep their usual meaning.
func writeRequestJSON(out *bufio.Writer, value reflect.Value, depth int) error {
	if depth > 256 {
		return &json.UnsupportedValueError{Value: value, Str: "request nesting exceeds 256 levels"}
	}
	if !value.IsValid() {
		_, err := out.WriteString("null")
		return err
	}
	if value.Kind() == reflect.Interface {
		if value.IsNil() {
			_, err := out.WriteString("null")
			return err
		}
		return writeRequestJSON(out, value.Elem(), depth+1)
	}
	if value.Kind() == reflect.Pointer && value.IsNil() {
		_, err := out.WriteString("null")
		return err
	}

	if parts, ok := value.Interface().(joinedString); ok {
		if err := out.WriteByte('"'); err != nil {
			return err
		}
		for _, part := range parts {
			if err := writeRequestString(out, part); err != nil {
				return err
			}
		}
		return out.WriteByte('"')
	}
	if _, ok := value.Interface().(json.Marshaler); ok {
		return writeRequestLeaf(out, value.Interface())
	}
	if _, ok := value.Interface().(encoding.TextMarshaler); ok {
		return writeRequestLeaf(out, value.Interface())
	}
	if _, ok := value.Interface().(json.Number); ok {
		return writeRequestLeaf(out, value.Interface())
	}
	if value.Kind() == reflect.Pointer {
		return writeRequestJSON(out, value.Elem(), depth+1)
	}

	switch value.Kind() {
	case reflect.String:
		if err := out.WriteByte('"'); err != nil {
			return err
		}
		if err := writeRequestString(out, value.String()); err != nil {
			return err
		}
		return out.WriteByte('"')
	case reflect.Map:
		if value.Type().Key().Kind() != reflect.String {
			return writeRequestLeaf(out, value.Interface())
		}
		if value.IsNil() {
			_, err := out.WriteString("null")
			return err
		}
		if err := out.WriteByte('{'); err != nil {
			return err
		}
		keys := value.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
		for i, key := range keys {
			if i > 0 {
				if err := out.WriteByte(','); err != nil {
					return err
				}
			}
			if err := writeRequestJSON(out, reflect.ValueOf(key.String()), depth+1); err != nil {
				return err
			}
			if err := out.WriteByte(':'); err != nil {
				return err
			}
			if err := writeRequestJSON(out, value.MapIndex(key), depth+1); err != nil {
				return err
			}
		}
		return out.WriteByte('}')
	case reflect.Slice, reflect.Array:
		if value.Kind() == reflect.Slice && (value.IsNil() || value.Type().Elem().Kind() == reflect.Uint8) {
			return writeRequestLeaf(out, value.Interface())
		}
		if err := out.WriteByte('['); err != nil {
			return err
		}
		for i := 0; i < value.Len(); i++ {
			if i > 0 {
				if err := out.WriteByte(','); err != nil {
					return err
				}
			}
			if err := writeRequestJSON(out, value.Index(i), depth+1); err != nil {
				return err
			}
		}
		return out.WriteByte(']')
	default:
		return writeRequestLeaf(out, value.Interface())
	}
}

func writeRequestLeaf(out *bufio.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}

// Chunk boundaries never split a valid UTF-8 rune. encoding/json supplies the
// exact escaping rules (including HTML, invalid UTF-8 and Unicode separators).
func writeRequestString(out *bufio.Writer, text string) error {
	for len(text) > 0 {
		n := min(len(text), 16<<10)
		for n < len(text) && n > 0 && !utf8.RuneStart(text[n]) {
			n--
		}
		if n == 0 {
			n = min(len(text), 16<<10)
		}
		// Base64 and ordinary ASCII need no escaping or temporary allocation.
		plain := true
		for _, ch := range []byte(text[:n]) {
			if ch < 0x20 || ch >= 0x80 || ch == '"' || ch == '\\' || ch == '<' || ch == '>' || ch == '&' {
				plain = false
				break
			}
		}
		if plain {
			if _, err := out.WriteString(text[:n]); err != nil {
				return err
			}
		} else {
			data, err := json.Marshal(text[:n])
			if err != nil {
				return err
			}
			if _, err := out.Write(data[1 : len(data)-1]); err != nil {
				return err
			}
		}
		text = text[n:]
	}
	return nil
}
