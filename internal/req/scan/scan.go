// Package scan finds the places in the test code that tag a test as proof of
// a requirement: req.Verifies(t, "<KEY>") in Go, verifies(ctx, "<KEY>") in
// Vitest and the annotation {type: 'netmap-requirement', description: '<KEY>'}
// in Playwright.
package scan

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Tag is one requirement key tagged in a test file.
type Tag struct {
	// Path is the file, relative to the scanned root, with forward slashes.
	Path string
	// Line counts from 1.
	Line int
	Key  string
}

var (
	goCall     = regexp.MustCompile(`\breq\.Verifies\(([^)]*)\)`)
	tsCall     = regexp.MustCompile(`\bverifies\(\s*\w+\s*,([^)]*)\)`)
	annotation = regexp.MustCompile(`type:\s*['"]netmap-requirement['"]\s*,\s*description:\s*(['"][^'"]*['"])`)
	keyLiteral = regexp.MustCompile("[\"'`]([A-Z][A-Z0-9_]*-[A-Z]*[0-9]+)[\"'`]")
)

var tsSuffixes = []string{".test.ts", ".test.tsx", ".spec.ts", ".spec.tsx", ".e2e.ts"}

// Tags walks root and returns every tag in its test files, ordered by path
// and line. Like the go tool, it skips testdata, node_modules and hidden
// directories; it skips dist as well.
func Tags(root string) ([]Tag, error) {
	var tags []Tag
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (name == "testdata" || name == "node_modules" || name == "dist" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		patterns := patternsFor(d.Name())
		if patterns == nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		found, err := scanFile(path, filepath.ToSlash(rel), patterns)
		tags = append(tags, found...)
		return err
	})
	sort.SliceStable(tags, func(i, j int) bool {
		if tags[i].Path != tags[j].Path {
			return tags[i].Path < tags[j].Path
		}
		return tags[i].Line < tags[j].Line
	})
	return tags, err
}

func patternsFor(name string) []*regexp.Regexp {
	if strings.HasSuffix(name, "_test.go") {
		return []*regexp.Regexp{goCall}
	}
	for _, s := range tsSuffixes {
		if strings.HasSuffix(name, s) {
			return []*regexp.Regexp{tsCall, annotation}
		}
	}
	return nil
}

func scanFile(path, rel string, patterns []*regexp.Regexp) ([]Tag, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var tags []Tag
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") {
			continue
		}
		for _, p := range patterns {
			for _, m := range p.FindAllStringSubmatch(line, -1) {
				for _, k := range keyLiteral.FindAllStringSubmatch(m[1], -1) {
					tags = append(tags, Tag{Path: rel, Line: n, Key: k[1]})
				}
			}
		}
	}
	return tags, sc.Err()
}
