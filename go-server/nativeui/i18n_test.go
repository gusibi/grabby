package nativeui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestChineseCatalogCoversLiterals parses the package and fails when a
// literal tr("…") key has no Chinese translation. Untranslated keys fall back
// to English by design, so without this guard a new label would silently stay
// English in the Chinese interface.
func TestChineseCatalogCoversLiterals(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var missing []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") ||
			strings.HasSuffix(name, "_test.go") || name == "i18n_zh.go" {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn, ok := call.Fun.(*ast.Ident)
			if !ok || fn.Name != "tr" || len(call.Args) == 0 {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			key, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if _, ok := zhMessages[key]; !ok {
				missing = append(missing, name+":"+strconv.Itoa(fset.Position(lit.Pos()).Line)+" "+strconv.Quote(key))
			}
			return true
		})
	}
	if len(missing) > 0 {
		t.Fatalf("tr keys without a Chinese translation:\n  %s", strings.Join(missing, "\n  "))
	}
}

func TestTrFallbackAndPlurals(t *testing.T) {
	old := uiLanguage()
	defer setUILanguage(old)

	setUILanguage(LanguageEN)
	if got := tr("Today"); got != "Today" {
		t.Fatalf("tr in English = %q, want Today", got)
	}
	if got := tr("Untranslated label"); got != "Untranslated label" {
		t.Fatalf("missing key should fall back to English, got %q", got)
	}
	if got := trn(1, "%d item", "%d items"); got != "%d item" {
		t.Fatalf("trn singular = %q", got)
	}
	if got := trn(2, "%d item", "%d items"); got != "%d items" {
		t.Fatalf("trn plural = %q", got)
	}
	if got := categoryDisplay("科技"); got != "Tech" {
		t.Fatalf("categoryDisplay 科技 = %q, want Tech", got)
	}

	setUILanguage(LanguageZH)
	if got := tr("Today"); got != "今天" {
		t.Fatalf("tr in Chinese = %q, want 今天", got)
	}
	if got := trn(1, "%d item", "%d items"); got != "%d 条内容" {
		t.Fatalf("trn in Chinese = %q", got)
	}
	if got := categoryDisplay("科技"); got != "科技" {
		t.Fatalf("categoryDisplay should keep Chinese names, got %q", got)
	}
	if got := categoryDisplay("AI"); got != "AI" {
		t.Fatalf("categoryDisplay should keep custom names, got %q", got)
	}
}
