package plist

import (
	"reflect"
	"testing"
)

func TestStructFieldInfoTags(t *testing.T) {
	type sample struct {
		NoTag               string
		Renamed             string `plist:"custom-name"`
		OmitEmptyOnly       string `plist:",omitempty"`
		RenamedOmitEmpty    string `plist:"other-name,omitempty"`
		CommaKey            string `plist:"Ap,ProductType"`
		CommaKeyOmitEmpty   string `plist:"Ap,BoardID,omitempty"`
		MultiCommaKey       string `plist:"a,b,c"`
		MultiCommaOmitEmpty string `plist:"x,y,z,omitempty"`
		LiteralDash         string `plist:"-,"`
		LiteralOmitEmptyKey string `plist:"foo,omitempty,"`
		Skipped             string `plist:"-"`
	}

	want := []struct {
		field     string
		name      string
		omitEmpty bool
	}{
		{"NoTag", "NoTag", false},
		{"Renamed", "custom-name", false},
		{"OmitEmptyOnly", "OmitEmptyOnly", true},
		{"RenamedOmitEmpty", "other-name", true},
		{"CommaKey", "Ap,ProductType", false},
		{"CommaKeyOmitEmpty", "Ap,BoardID", true},
		{"MultiCommaKey", "a,b,c", false},
		{"MultiCommaOmitEmpty", "x,y,z", true},
		{"LiteralDash", "-", false},
		{"LiteralOmitEmptyKey", "foo,omitempty", false},
	}

	tinfo, err := getTypeInfo(reflect.TypeOf(sample{}))
	if err != nil {
		t.Fatalf("getTypeInfo: %v", err)
	}
	if len(tinfo.fields) != len(want) {
		t.Fatalf("got %d fields, want %d: %+v", len(tinfo.fields), len(want), tinfo.fields)
	}
	for i, w := range want {
		got := tinfo.fields[i]
		gotOmit := got.omitEmptyDepthMap != 0
		if got.name != w.name || gotOmit != w.omitEmpty {
			t.Errorf("%s: got {name:%q omitEmpty:%v}, want {name:%q omitEmpty:%v}",
				w.field, got.name, gotOmit, w.name, w.omitEmpty)
		}
	}
}

func TestCommaKeyRoundTrip(t *testing.T) {
	type manifest struct {
		ProductType string `plist:"Ap,ProductType"`
		BoardID     string `plist:"Ap,BoardID,omitempty"`
		Plain       string `plist:"plain-key"`
	}

	in := manifest{
		ProductType: "Macmini9,1",
		Plain:       "ok",
	}

	data, err := Marshal(in, XMLFormat)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var raw map[string]interface{}
	if _, err := Unmarshal(data, &raw); err != nil {
		t.Fatalf("Unmarshal raw: %v", err)
	}
	if raw["Ap,ProductType"] != "Macmini9,1" {
		t.Fatalf("expected key Ap,ProductType=Macmini9,1, got %v", raw)
	}
	if _, exists := raw["Ap,BoardID"]; exists {
		t.Fatalf("expected Ap,BoardID to be omitted, got %v", raw)
	}
	if raw["plain-key"] != "ok" {
		t.Fatalf("expected key plain-key=ok, got %v", raw)
	}

	var out manifest
	if _, err := Unmarshal(data, &out); err != nil {
		t.Fatalf("Unmarshal struct: %v", err)
	}
	if out != in {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", out, in)
	}
}
