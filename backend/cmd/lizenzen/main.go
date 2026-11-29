// SPDX-License-Identifier: MIT

// Command lizenzen prüft die Lizenzen aller Module, die ins Programm eingebaut werden.
// Erlaubt sind nur Lizenzen, die mit MIT vereinbar sind, und jedes Modul muss in
// THIRD_PARTY.md stehen. Aufruf im Ordner backend/: go run ./cmd/lizenzen
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// allowed sind die Lizenzen, die eingebaut werden dürfen. MPL-2.0 nur unverändert.
var allowed = map[string]bool{
	"MIT": true, "ISC": true, "BSD-2-Clause": true, "BSD-3-Clause": true, "Apache-2.0": true, "MPL-2.0": true,
	"Public-Domain": true,
}

type module struct {
	Path, Dir string
	Licenses  []string
}

func main() {
	pkg := flag.String("pkg", "./cmd/sfdockl", "Paket, dessen Abhängigkeiten geprüft werden")
	third := flag.String("third-party", "../THIRD_PARTY.md", "Datei mit der Liste der Fremdbibliotheken")
	flag.Parse()

	mods, err := listModules(*pkg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Module nicht lesbar:", err)
		os.Exit(2)
	}
	doc, err := os.ReadFile(*third)
	if err != nil {
		fmt.Fprintln(os.Stderr, "THIRD_PARTY.md nicht lesbar:", err)
		os.Exit(2)
	}
	listed := listedModules(string(doc))

	bad := 0
	for _, m := range mods {
		var problems []string
		if len(m.Licenses) == 0 {
			problems = append(problems, "keine Lizenzdatei gefunden")
		}
		for _, l := range m.Licenses {
			if !allowed[l] {
				problems = append(problems, "Lizenz nicht erlaubt: "+l)
			}
		}
		if !listed[m.Path] {
			problems = append(problems, "fehlt in THIRD_PARTY.md")
		}
		mark := "ok  "
		if len(problems) > 0 {
			mark = "FEHLER"
			bad++
		}
		fmt.Printf("%-6s %-45s %s", mark, m.Path, strings.Join(m.Licenses, ", "))
		if len(problems) > 0 {
			fmt.Printf("  (%s)", strings.Join(problems, "; "))
		}
		fmt.Println()
	}
	fmt.Printf("%d Module geprüft, %d mit Fehlern\n", len(mods), bad)
	if bad > 0 {
		os.Exit(1)
	}
}

// listModules liefert alle Fremdmodule, aus denen pkg Pakete einbaut (ohne Test-Abhängigkeiten).
func listModules(pkg string) ([]module, error) {
	out, err := exec.Command("go", "list", "-deps",
		"-f", "{{with .Module}}{{if not .Main}}{{.Path}}|{{.Dir}}{{end}}{{end}}", pkg).Output()
	if err != nil {
		return nil, cmdErr(err)
	}
	seen := map[string]bool{}
	var mods []module
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		path, dir, _ := strings.Cut(sc.Text(), "|")
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		if dir == "" { // Bau aus vendor/: dort liegt das Modul unter seinem Pfad
			dir = filepath.Join("vendor", filepath.FromSlash(path))
		}
		lic, err := licensesIn(dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		mods = append(mods, module{Path: path, Dir: dir, Licenses: lic})
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].Path < mods[j].Path })
	return mods, sc.Err()
}

var reLicenseFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying)`)

// licensesIn erkennt die Lizenzen aller Lizenzdateien im Hauptordner eines Moduls.
func licensesIn(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !reLicenseFile.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		for _, l := range Classify(string(b)) {
			found[l] = true
		}
	}
	var out []string
	for l := range found {
		out = append(out, l)
	}
	sort.Strings(out)
	return out, nil
}

var reSpace = regexp.MustCompile(`\s+`)

// Classify erkennt die Lizenzen in einem Lizenztext. Eine Datei kann mehrere enthalten
// (z. B. klauspost/compress). Unbekannter Text ergibt "unbekannt".
func Classify(text string) []string {
	t := reSpace.ReplaceAllString(strings.ToLower(text), " ")
	var out []string
	add := func(cond bool, name string) {
		if cond {
			out = append(out, name)
		}
	}
	if t = strings.TrimSpace(t); !strings.Contains(t, " ") {
		return nil // nur ein Link (z. B. Herkunft eines Logos), keine Lizenz
	}
	mpl := strings.Contains(t, "mozilla public license") && strings.Contains(t, "2.0")
	// Der MPL-Text selbst nennt die GPL als „Secondary License“, das zählt nicht.
	add(!mpl && (strings.Contains(t, "gnu general public license") || strings.Contains(t, "gnu lesser general public") ||
		strings.Contains(t, "gnu affero general public")), "GPL")
	add(mpl, "MPL-2.0")
	add(strings.Contains(t, "dedicated to the public domain") || strings.Contains(t, "is public domain"), "Public-Domain")
	add(strings.Contains(t, "apache license") && strings.Contains(t, "version 2.0"), "Apache-2.0")
	add(strings.Contains(t, "permission is hereby granted, free of charge"), "MIT")
	add(strings.Contains(t, "permission to use, copy, modify, and/or distribute this software for any purpose") ||
		strings.Contains(t, "permission to use, copy, modify, and distribute this software for any purpose"), "ISC")
	if strings.Contains(t, "redistribution and use in source and binary forms") {
		if strings.Contains(t, "neither the name") || strings.Contains(t, "names of its contributors may") {
			out = append(out, "BSD-3-Clause")
		} else {
			out = append(out, "BSD-2-Clause")
		}
	}
	if len(out) == 0 {
		out = append(out, "unbekannt")
	}
	return out
}

var reModule = regexp.MustCompile(`[a-z0-9.-]+\.[a-z]{2,}(/[A-Za-z0-9._~-]+)*`)

// listedModules sammelt alle Modulpfade, die in THIRD_PARTY.md vorkommen.
func listedModules(doc string) map[string]bool {
	m := map[string]bool{}
	for _, p := range reModule.FindAllString(doc, -1) {
		m[p] = true
	}
	return m
}

func cmdErr(err error) error {
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
	}
	return err
}
