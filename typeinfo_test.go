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
		CommaKey            string `plist:"'Ap,ProductType'"`
		CommaKeyOmitEmpty   string `plist:"'Ap,BoardID',omitempty"`
		MultiCommaKey       string `plist:"'a,b,c'"`
		MultiCommaOmitEmpty string `plist:"'x,y,z',omitempty"`
		LiteralDash         string `plist:"'-'"`
		LiteralDashLegacy   string `plist:"-,"`
		LiteralOmitEmptyKey string `plist:"'foo,omitempty'"`
		EscapedQuotes       string `plist:"'it\\'s \"quoted\"'"`
		EscapedBackslash    string `plist:"'a\\\\b'"`
		UnicodeEscape       string `plist:"'a\\u002cb'"`
		EmptyQuoted         string `plist:"''"`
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
		{"LiteralDashLegacy", "-", false},
		{"LiteralOmitEmptyKey", "foo,omitempty", false},
		{"EscapedQuotes", `it's "quoted"`, false},
		{"EscapedBackslash", `a\b`, false},
		{"UnicodeEscape", "a,b", false},
		{"EmptyQuoted", "", false},
	}

	// LiteralDash and LiteralDashLegacy share the key "-"; addFieldInfo keeps
	// the later one at the same depth, so test LiteralDash separately below.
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

	type dashOnly struct {
		Dash string `plist:"'-'"`
	}
	dtinfo, err := getTypeInfo(reflect.TypeOf(dashOnly{}))
	if err != nil {
		t.Fatalf("getTypeInfo(dashOnly): %v", err)
	}
	if len(dtinfo.fields) != 1 || dtinfo.fields[0].name != "-" || dtinfo.fields[0].omitEmptyDepthMap != 0 {
		t.Fatalf("dashOnly: got %+v, want single field named \"-\"", dtinfo.fields)
	}
}

func TestStructFieldInfoMalformedTags(t *testing.T) {
	cases := []struct {
		name string
		val  interface{}
	}{
		{
			name: "unterminated single quote",
			val: struct {
				A string `plist:"'Ap,ProductType"`
			}{},
		},
		{
			name: "invalid escape sequence",
			val: struct {
				A string `plist:"'bad\\qescape'"`
			}{},
		},
		{
			name: "trailing characters without comma",
			val: struct {
				A string `plist:"'Ap,ProductType'extra"`
			}{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := getTypeInfo(reflect.TypeOf(tc.val)); err == nil {
				t.Fatalf("getTypeInfo(%s): expected error, got nil", tc.name)
			}
			if _, err := Marshal(tc.val, XMLFormat); err == nil {
				t.Fatalf("Marshal(%s): expected error, got nil", tc.name)
			}
		})
	}
}
