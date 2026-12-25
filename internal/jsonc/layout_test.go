package jsonc

import "testing"

func TestOwnLayout(t *testing.T) {
	for text, want := range map[string]bool{
		"{}\n": true, "{}": true, "{\n}\n": true,
		"{\n  \"a\": {\n    \"b\": [\n      1,\n      {\"c\":[2, 3]}\n    ]\n  }\n}\n": true,
		"{\n  \"a\": \"x\\n\\n  y\"\n}\n":                                              true,
		"\n{}\n":                                                                       false,
		"{}\n\n":                                                                       false,
		"{\n\n}\n":                                                                     false,
		"{ }\n":                                                                        false,
		"{}\r\n":                                                                       false,
		"{} // a\n":                                                                    false,
		"{\n\n  \"a\": 1\n}\n":                                                         false,
		"{\n  \"a\": 1 \n}\n":                                                          false,
		"{\n  \"a\":  1\n}\n":                                                          false,
		"{\n  \"a\" : 1\n}\n":                                                          false,
		"{\n    \"a\": 1\n}\n":                                                         false,
		"{\n\t\"a\": 1\n}\n":                                                           false,
		"{\n  \"a\": 1,\n\n  \"b\": 2\n}\n":                                            false,
		"{\n  /* a */ \"a\": 1\n}\n":                                                   false,
	} {
		if got := OwnLayout(text); got != want {
			t.Errorf("OwnLayout(%q) = %v", text, got)
		}
	}
}
