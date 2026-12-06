package plist

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

func isEmptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Interface, reflect.Ptr:
		return v.IsNil()
	}
	return false
}

// typeInfo holds details for the plist representation of a type.
type typeInfo struct {
	fields []fieldInfo
}

// fieldInfo holds details for the plist representation of a single field.
type fieldInfo struct {
	idx  []int
	name string

	// omitEmptyDepthMap stores, for each entry in idx, whether at that level the user had specified
	// omitempty. This matters for anonymous embedded structs, where the index path to a given field
	// may traverse different struct types
	//
	// For example, given struct S{ *I } and struct I{ V int }, the path to V is [0,0].
	// If S.I were marked `omitempty`, we would need to record that omitempty was seen at the first index entry.
	//    *I,         int
	// [   0,           0 ]
	// [omit, do not omit ]
	//
	// As an optimization, we store it as a bit field. This means anonymous embedded structs more than 64 entries
	// may forget their omitempty states.
	omitEmptyDepthMap uint64
}

var tinfoMap = make(map[reflect.Type]*typeInfo)
var tinfoLock sync.RWMutex

// getTypeInfo returns the typeInfo structure with details necessary
// for marshalling and unmarshalling typ.
func getTypeInfo(typ reflect.Type) (*typeInfo, error) {
	tinfoLock.RLock()
	tinfo, ok := tinfoMap[typ]
	tinfoLock.RUnlock()
	if ok {
		return tinfo, nil
	}
	tinfo = &typeInfo{}
	if typ.Kind() == reflect.Struct {
		n := typ.NumField()
		for i := 0; i < n; i++ {
			f := typ.Field(i)
			if f.PkgPath != "" || f.Tag.Get("plist") == "-" {
				continue // Private field
			}

			finfo, err := structFieldInfo(typ, &f)
			if err != nil {
				return nil, err
			}

			// For embedded structs, embed its fields.
			if f.Anonymous {
				t := f.Type
				if t.Kind() == reflect.Ptr {
					t = t.Elem()
				}
				if t.Kind() == reflect.Struct {
					inner, err := getTypeInfo(t)
					if err != nil {
						return nil, err
					}
					for _, innerFinfo := range inner.fields {
						innerFinfo.idx = append(finfo.idx, innerFinfo.idx...)
						innerFinfo.omitEmptyDepthMap = finfo.omitEmptyDepthMap | (innerFinfo.omitEmptyDepthMap << uint(len(finfo.idx)))
						if err := addFieldInfo(typ, tinfo, &innerFinfo); err != nil {
							return nil, err
						}
					}
					continue
				}
			}

			// Add the field if it doesn't conflict with other fields.
			if err := addFieldInfo(typ, tinfo, finfo); err != nil {
				return nil, err
			}
		}
	}
	tinfoLock.Lock()
	tinfoMap[typ] = tinfo
	tinfoLock.Unlock()
	return tinfo, nil
}

// structFieldInfo builds and returns a fieldInfo for f.
func structFieldInfo(typ reflect.Type, f *reflect.StructField) (*fieldInfo, error) {
	finfo := &fieldInfo{idx: f.Index}

	tag := f.Tag.Get("plist")

	var name, rest string
	var hasName bool
	if strings.HasPrefix(tag, "'") {
		var err error
		name, rest, err = parseSingleQuoted(tag)
		if err != nil {
			return nil, fmt.Errorf("plist: field %s.%s has malformed tag: %v", typ.Name(), f.Name, err)
		}
		if rest != "" {
			if !strings.HasPrefix(rest, ",") {
				return nil, fmt.Errorf("plist: field %s.%s has unexpected characters after quoted name in tag %q", typ.Name(), f.Name, tag)
			}
			rest = rest[1:]
		}
		hasName = true
	} else if idx := strings.IndexByte(tag, ','); idx >= 0 {
		name, rest = tag[:idx], tag[idx+1:]
		hasName = name != ""
	} else {
		name = tag
		hasName = name != ""
	}

	if rest != "" {
		for _, flag := range strings.Split(rest, ",") {
			switch flag {
			case "omitempty":
				finfo.omitEmptyDepthMap = 1 << uint(len(f.Index)-1)
			}
		}
	}

	if hasName {
		finfo.name = name
	} else {
		finfo.name = f.Name
	}
	return finfo, nil
}

// parseSingleQuoted parses a single-quoted string at the start of in using Go
// string escape syntax (matching encoding/json/v2), returning the unquoted
// value and the remaining unconsumed suffix.
func parseSingleQuoted(in string) (string, string, error) {
	var inEscape bool
	b := []byte{'"'}
	n := 1 // skip opening '\''
	for n < len(in) {
		r, rn := utf8.DecodeRuneInString(in[n:])
		switch {
		case inEscape:
			if r == '\'' {
				b = b[:len(b)-1] // unescape \' => '
			}
			inEscape = false
		case r == '\\':
			inEscape = true
		case r == '"':
			b = append(b, '\\') // escape " => \"
		case r == '\'':
			b = append(b, '"')
			n++
			out, err := strconv.Unquote(string(b))
			if err != nil {
				return "", "", fmt.Errorf("invalid single-quoted string: %s", in[:n])
			}
			return out, in[n:], nil
		}
		b = append(b, in[n:n+rn]...)
		n += rn
	}
	return "", "", fmt.Errorf("single-quoted string not terminated: %s", in)
}

// addFieldInfo adds finfo to tinfo.fields if there are no
// conflicts, or if conflicts arise from previous fields that were
// obtained from deeper embedded structures than finfo. In the latter
// case, the conflicting entries are dropped.
// A conflict occurs when the path (parent + name) to a field is
// itself a prefix of another path, or when two paths match exactly.
// It is okay for field paths to share a common, shorter prefix.
func addFieldInfo(typ reflect.Type, tinfo *typeInfo, newf *fieldInfo) error {
	var conflicts []int
	// First, figure all conflicts. Most working code will have none.
	for i := range tinfo.fields {
		oldf := &tinfo.fields[i]
		if newf.name == oldf.name {
			conflicts = append(conflicts, i)
		}
	}

	// Without conflicts, add the new field and return.
	if conflicts == nil {
		tinfo.fields = append(tinfo.fields, *newf)
		return nil
	}

	// If any conflict is shallower, ignore the new field.
	// This matches the Go field resolution on embedding.
	for _, i := range conflicts {
		if len(tinfo.fields[i].idx) < len(newf.idx) {
			return nil
		}
	}

	// Otherwise, the new field is shallower, and thus takes precedence,
	// so drop the conflicting fields from tinfo and append the new one.
	for c := len(conflicts) - 1; c >= 0; c-- {
		i := conflicts[c]
		copy(tinfo.fields[i:], tinfo.fields[i+1:])
		tinfo.fields = tinfo.fields[:len(tinfo.fields)-1]
	}
	tinfo.fields = append(tinfo.fields, *newf)
	return nil
}

// valueForWriting returns v's field value corresponding to finfo.
// It's equivalent to v.FieldByIndex(finfo.idx), but initializes
// and dereferences pointers as necessary.
func (finfo *fieldInfo) valueForWriting(v reflect.Value) reflect.Value {
	for i, x := range finfo.idx {
		if i > 0 {
			t := v.Type()
			if t.Kind() == reflect.Ptr && t.Elem().Kind() == reflect.Struct {
				if v.IsNil() {
					v.Set(reflect.New(v.Type().Elem()))
				}
				v = v.Elem()
			}
		}
		v = v.Field(x)
	}
	return v
}

// valueForWriting returns v's field value corresponding to finfo.
// It's equivalent to v.FieldByIndex(finfo.idx), but bails out if one of the
// indices indicated that it should be omitted if it's empty and it is empty.
func (finfo *fieldInfo) value(v reflect.Value) reflect.Value {
	for i, x := range finfo.idx {
		t := v.Type()
		if t.Kind() == reflect.Ptr && t.Elem().Kind() == reflect.Struct {
			v = v.Elem()
		}

		v = v.Field(x)

		if (finfo.omitEmptyDepthMap&(1<<uint(i))) != 0 && isEmptyValue(v) {
			return reflect.Value{}
		}
	}
	return v
}
