// SPDX-License-Identifier: MIT

package main

import (
	"slices"
	"testing"
)

func TestClassify(t *testing.T) {
	for text, want := range map[string][]string{
		"MIT License\n\nPermission is hereby granted, free of charge, to any person":         {"MIT"},
		"Redistribution and use in source and binary forms, with or without modification":    {"BSD-2-Clause"},
		"Redistribution and use in source and binary forms ... Neither the name of Google":   {"BSD-3-Clause"},
		"Mozilla Public License Version 2.0 ... means either the GNU General Public License": {"MPL-2.0"},
		"GNU GENERAL PUBLIC LICENSE Version 3":                                               {"GPL"},
		"Apache License\n Version 2.0, January 2004":                                         {"Apache-2.0"},
		"Permission to use, copy, modify, and/or distribute this software for any purpose":   {"ISC"},
		"SQLite Is Public Domain":                            {"Public-Domain"},
		"Alle Rechte vorbehalten.":                           {"unbekannt"},
		"https://commons.wikimedia.org/wiki/File:Logo.png\n": nil,
	} {
		if got := Classify(text); !slices.Equal(got, want) {
			t.Errorf("Classify(%q) = %v, will %v", text, got, want)
		}
	}
}

func TestListedModules(t *testing.T) {
	m := listedModules("| golang.org/x/net, golang.org/x/sys | x | BSD |\n| github.com/nwaples/rardecode/v2 | RAR |")
	for _, p := range []string{"golang.org/x/net", "golang.org/x/sys", "github.com/nwaples/rardecode/v2"} {
		if !m[p] {
			t.Errorf("%s nicht erkannt", p)
		}
	}
}
