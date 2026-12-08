// Package bencode implements the BitTorrent bencoding format (BEP 3).
//
// Decoded values use these Go types: int64 for integers, string for byte
// strings, []any for lists and map[string]any for dictionaries.
package bencode

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
)

const maxDepth = 128

// Raw is an already-encoded value; Encode writes it unchanged.
type Raw []byte

// Decode parses data, which must hold exactly one bencoded value.
func Decode(data []byte) (any, error) {
	v, n, err := DecodePrefix(data)
	if err != nil {
		return nil, err
	}
	if n != len(data) {
		return nil, fmt.Errorf("bencode: %d trailing bytes after value", len(data)-n)
	}
	return v, nil
}

// DecodePrefix parses the value at the start of data and reports how many
// bytes it used. Anything after it is left alone.
func DecodePrefix(data []byte) (any, int, error) {
	d := decoder{data: data}
	v, err := d.value(0)
	if err != nil {
		return nil, 0, err
	}
	return v, d.pos, nil
}

// RawDictValue returns the encoded bytes of key's value in the top-level
// dictionary held by data. It is how the info dictionary is hashed exactly
// as it appears on the wire.
func RawDictValue(data []byte, key string) ([]byte, error) {
	d := decoder{data: data}
	if err := d.expect('d'); err != nil {
		return nil, err
	}
	for {
		if d.pos >= len(d.data) {
			return nil, io.ErrUnexpectedEOF
		}
		if d.data[d.pos] == 'e' {
			return nil, fmt.Errorf("bencode: key %q not found", key)
		}
		k, err := d.str()
		if err != nil {
			return nil, err
		}
		start := d.pos
		if _, err := d.value(1); err != nil {
			return nil, err
		}
		if k == key {
			return data[start:d.pos], nil
		}
	}
}

type decoder struct {
	data []byte
	pos  int
}

func (d *decoder) expect(c byte) error {
	if d.pos >= len(d.data) {
		return io.ErrUnexpectedEOF
	}
	if d.data[d.pos] != c {
		return fmt.Errorf("bencode: expected %q at offset %d, got %q", c, d.pos, d.data[d.pos])
	}
	d.pos++
	return nil
}

func (d *decoder) value(depth int) (any, error) {
	if depth > maxDepth {
		return nil, errors.New("bencode: nesting too deep")
	}
	if d.pos >= len(d.data) {
		return nil, io.ErrUnexpectedEOF
	}
	switch c := d.data[d.pos]; {
	case c == 'i':
		n, err := d.integer()
		if err != nil {
			return nil, err
		}
		return n, nil
	case c >= '0' && c <= '9':
		s, err := d.str()
		if err != nil {
			return nil, err
		}
		return s, nil
	case c == 'l':
		d.pos++
		list := []any{}
		for {
			if d.pos >= len(d.data) {
				return nil, io.ErrUnexpectedEOF
			}
			if d.data[d.pos] == 'e' {
				d.pos++
				return list, nil
			}
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
	case c == 'd':
		d.pos++
		dict := map[string]any{}
		for {
			if d.pos >= len(d.data) {
				return nil, io.ErrUnexpectedEOF
			}
			if d.data[d.pos] == 'e' {
				d.pos++
				return dict, nil
			}
			k, err := d.str()
			if err != nil {
				return nil, err
			}
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			dict[k] = v
		}
	default:
		return nil, fmt.Errorf("bencode: unexpected byte %q at offset %d", c, d.pos)
	}
}

func (d *decoder) integer() (int64, error) {
	d.pos++ // 'i'
	end := bytes.IndexByte(d.data[d.pos:], 'e')
	if end < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	s := d.data[d.pos : d.pos+end]
	digits := s
	if len(digits) > 0 && digits[0] == '-' {
		digits = digits[1:]
	}
	valid := len(digits) > 0 && (digits[0] != '0' || (len(digits) == 1 && len(s) == len(digits)))
	for _, c := range digits {
		if c < '0' || c > '9' {
			valid = false
		}
	}
	if !valid {
		return 0, fmt.Errorf("bencode: invalid integer %q", s)
	}
	n, err := strconv.ParseInt(string(s), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("bencode: invalid integer %q", s)
	}
	d.pos += end + 1
	return n, nil
}

func (d *decoder) str() (string, error) {
	colon := bytes.IndexByte(d.data[d.pos:], ':')
	if colon < 0 {
		return "", io.ErrUnexpectedEOF
	}
	digits := d.data[d.pos : d.pos+colon]
	if len(digits) == 0 || len(digits) > 12 || (len(digits) > 1 && digits[0] == '0') {
		return "", fmt.Errorf("bencode: invalid string length at offset %d", d.pos)
	}
	n := 0
	for _, c := range digits {
		if c < '0' || c > '9' {
			return "", fmt.Errorf("bencode: invalid string length at offset %d", d.pos)
		}
		n = n*10 + int(c-'0')
	}
	start := d.pos + colon + 1
	if n > len(d.data)-start {
		return "", io.ErrUnexpectedEOF
	}
	d.pos = start + n
	return string(d.data[start:d.pos]), nil
}

// Encode encodes v. It accepts Raw, string, []byte, integer types, bool,
// []any, []string and map[string]any (keys are written sorted, as BEP 3 requires).
func Encode(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := encode(&b, v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func encode(b *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case Raw:
		b.Write(x)
	case string:
		b.WriteString(strconv.Itoa(len(x)))
		b.WriteByte(':')
		b.WriteString(x)
	case []byte:
		b.WriteString(strconv.Itoa(len(x)))
		b.WriteByte(':')
		b.Write(x)
	case int:
		writeInt(b, int64(x))
	case int64:
		writeInt(b, x)
	case int32:
		writeInt(b, int64(x))
	case uint16:
		writeInt(b, int64(x))
	case uint32:
		writeInt(b, int64(x))
	case uint64:
		writeInt(b, int64(x))
	case bool:
		if x {
			writeInt(b, 1)
		} else {
			writeInt(b, 0)
		}
	case []any:
		b.WriteByte('l')
		for _, e := range x {
			if err := encode(b, e); err != nil {
				return err
			}
		}
		b.WriteByte('e')
	case []string:
		b.WriteByte('l')
		for _, e := range x {
			_ = encode(b, e)
		}
		b.WriteByte('e')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('d')
		for _, k := range keys {
			_ = encode(b, k)
			if err := encode(b, x[k]); err != nil {
				return err
			}
		}
		b.WriteByte('e')
	default:
		return fmt.Errorf("bencode: cannot encode %T", v)
	}
	return nil
}

func writeInt(b *bytes.Buffer, n int64) {
	b.WriteByte('i')
	b.WriteString(strconv.FormatInt(n, 10))
	b.WriteByte('e')
}
