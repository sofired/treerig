package style

import (
	"fmt"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// integrationTag is the build tag the go job in .github/workflows/go.yml
// runs every test with.
const integrationTag = "integration"

// The go job runs the tests once, with -tags integration, and counts on that
// build compiling every file the plain one does. A file whose build
// constraint can hold without the tag and fail with it would run only in a
// plain build, which no CI step makes, so it would silently never run.
func TestNoFileExcludesTheIntegrationBuild(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	scanned := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "testdata", "dist", ".git":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		reason, err := integrationExclusion(src)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		scanned++
		if reason != "" {
			rel, _ := filepath.Rel(root, path)
			problems = append(problems, rel+": "+reason)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 50 {
		t.Fatalf("scanned only %d files from %s; the walk is not seeing the module", scanned, root)
	}
	if len(problems) > 0 {
		t.Fatalf("files CI would never run: it runs every test once, with -tags %s "+
			"(go.yml, \"Tests\"); drop the negation or move the code:\n  %s",
			integrationTag, strings.Join(problems, "\n  "))
	}
}

// TestIntegrationExclusionDetector proves the check sees what it looks for,
// so a clean module means clean and not a detector that stopped matching.
func TestIntegrationExclusionDetector(t *testing.T) {
	for _, tc := range []struct {
		src      string
		excluded bool
	}{
		{"//go:build !integration\n\npackage x\n", true},
		{"// A comment first.\n\n//go:build linux && !integration\n\npackage x\n", true},
		{"//go:build !(integration || darwin)\n\npackage x\n", true},
		{"//go:build !(integration && linux)\n\npackage x\n", true},
		{"\ufeff//go:build !integration\n\npackage x\n", true},
		{"/* a\npackage notes\n*/\n//go:build !integration\n\npackage x\n", true},
		{"// " + strings.Repeat("x", 70000) + "\n//go:build !integration\n\npackage x\n", true},
		{"//go:build integration\n\npackage x\n", false},
		{"//go:build integration || !darwin\n\npackage x\n", false},
		{"//go:build linux\n\npackage x\n", false},
		{"/*\n//go:build !integration\n*/\n\npackage x\n", false}, // inside a block comment it is no constraint
		{"package x\n\n//go:build !integration\n", false},         // nor after the package clause
		{"package x\n", false},
	} {
		reason, err := integrationExclusion([]byte(tc.src))
		if err != nil {
			t.Errorf("integrationExclusion(%.60q): %v", tc.src, err)
			continue
		}
		if got := reason != ""; got != tc.excluded {
			t.Errorf("integrationExclusion(%.60q) reports an exclusion: %v, want %v", tc.src, got, tc.excluded)
		}
	}
}

// integrationExclusion returns why a Go file's build constraint keeps it out
// of the integration build, or "" when it does not. It reads the file as the
// go tool does: only a //go:build line comment before the package clause is a
// constraint. A constraint that does not parse is an error.
func integrationExclusion(src []byte) (string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", src,
		parser.ParseComments|parser.PackageClauseOnly|parser.SkipObjectResolution)
	if err != nil {
		return "", err
	}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if comment.Slash >= file.Package {
				return "", nil
			}
			if !constraint.IsGoBuild(comment.Text) {
				continue
			}
			expr, err := constraint.Parse(comment.Text)
			if err != nil {
				return "", fmt.Errorf("build constraint %q: %w", comment.Text, err)
			}
			if negatesIntegration(expr, false) {
				return fmt.Sprintf("its build constraint (%s) can hold without -tags %s and fail with it",
					comment.Text, integrationTag), nil
			}
		}
	}
	return "", nil
}

// negatesIntegration reports whether expr mentions the integration tag under
// an odd number of negations. That is the only way a constraint can hold in
// the plain build and not in the integration one, so the check misses none;
// it is conservative, and would also flag a redundant form such as
// "integration || !integration".
func negatesIntegration(expr constraint.Expr, negated bool) bool {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		return negated && e.Tag == integrationTag
	case *constraint.NotExpr:
		return negatesIntegration(e.X, !negated)
	case *constraint.AndExpr:
		return negatesIntegration(e.X, negated) || negatesIntegration(e.Y, negated)
	case *constraint.OrExpr:
		return negatesIntegration(e.X, negated) || negatesIntegration(e.Y, negated)
	}
	return false
}
