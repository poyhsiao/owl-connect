package providers

import (
	"strings"
	"testing"
)

func TestTriggerCanonicalJSONMatchesJSStringify(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"negative zero", `{"a":-0}`, `{"a":0}`},
		{"small fixed notation", `{"a":0.00001,"b":1e-6}`, `{"a":0.00001,"b":0.000001}`},
		{"small scientific notation", `{"a":1e-7}`, `{"a":1e-7}`},
		{"large scientific notation", `{"a":1e21}`, `{"a":1e+21}`},
		{"normalized number", `{"a":1.00,"b":1e2}`, `{"a":1,"b":100}`},
		{"unescaped separators and HTML", `{"a":"\u2028\u2029","b":"\u0041\u003cb\u003e"}`, "{\"a\":\"\u2028\u2029\",\"b\":\"A<b>\"}"},
		{"control character escaping", `{"a":"\n\t"}`, `{"a":"\n\t"}`},
		{"duplicate keys keep first position", `{"a":1,"b":2,"a":3}`, `{"a":3,"b":2}`},
		{"nested key order", `[{"z":1,"a":[true,null,"x"]}]`, `[{"z":1,"a":[true,null,"x"]}]`},
		{"integer index keys first", `{"z":1,"10":"ten","2":"two"}`, `{"2":"two","10":"ten","z":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := TriggerCanonicalJSON([]byte(tc.raw))
			if !ok || string(got) != tc.want {
				t.Fatalf("canonical = %q ok=%v, want %q", got, ok, tc.want)
			}
		})
	}
	if _, ok := TriggerCanonicalJSON([]byte(`{"a":`)); ok {
		t.Fatal("invalid JSON was accepted")
	}
	deep := strings.Repeat(`{"x":`, triggerCanonicalMaxDepth+2) + "1" + strings.Repeat("}", triggerCanonicalMaxDepth+2)
	if _, ok := TriggerCanonicalJSON([]byte(deep)); ok {
		t.Fatal("excessive nesting was accepted")
	}
}
