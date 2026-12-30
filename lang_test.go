package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func isJapanese(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r > 0x3000 && r < 0xA000 || r >= 0xFF00 && r < 0xFFF0 })
}

// 画面や端末に出る日本語が、どれも T を通っていて英訳もあること
func TestTranslations(t *testing.T) {
	verbs := regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`)
	used := map[string]bool{}
	need := func(where, s string) {
		en, ok := english[s]
		if used[s] = true; !ok {
			t.Errorf("%s: 英訳がない: %q", where, s)
		} else if isJapanese(en) {
			t.Errorf("%s: 英訳に日本語が混ざっている: %q", where, en)
		} else if a, b := verbs.FindAllString(s, -1), verbs.FindAllString(en, -1); strings.Contains(s, "%") && !slices.Equal(a, b) {
			t.Errorf("%s: 書式が違う: %q %q", where, a, b)
		} else if strings.HasSuffix(s, "\n") != strings.HasSuffix(en, "\n") {
			t.Errorf("%s: 最後の改行が違う: %q", where, s)
		}
	}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "en.go" {
			continue
		}
		set := token.NewFileSet()
		x, err := parser.ParseFile(set, f, nil, 0)
		must(t, err)
		for _, d := range x.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || f == "shape.go" || fn.Name.Name == "boneLabel" { // 名前の表
				continue
			}
			passed := map[ast.Node]bool{}
			ast.Inspect(fn, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.CallExpr:
					if id, ok := v.Fun.(*ast.Ident); ok && (id.Name == "T" || id.Name == "add") {
						for _, a := range v.Args {
							l, ok := a.(*ast.BasicLit)
							if ok && id.Name == "T" {
								s, _ := strconv.Unquote(l.Value)
								need(set.Position(v.Pos()).String(), s)
							}
							passed[a] = true
						}
					}
				case *ast.BasicLit:
					if s, _ := strconv.Unquote(v.Value); v.Kind == token.STRING && isJapanese(s) && !passed[v] && !slices.Contains([]string{"日本語", "自動", " ,、\t　"}, s) {
						t.Errorf("%s: T を通していない: %q", set.Position(v.Pos()), s)
					}
				}
				return true
			})
		}
	}
	for _, s := range []string{usage, scriptUsage, scriptRules, firstStatus, groupBalance, groupFigure} {
		need("定数", s)
	}
	for _, c := range commands {
		if s := english["doc "+c.name]; s == "" || isJapanese(s) {
			t.Error("説明の英訳がない: ", c.name)
		}
		used["doc "+c.name] = true
	}
	for _, x := range motions {
		need("動き", x.name)
	}
	for _, x := range presets {
		need("プリセット", x.name)
	}
	names := map[string]bool{}
	for _, x := range bodyParams {
		need("体型", x.name)
		if k := strings.ToLower(english[x.name]); names[k] {
			t.Error("体型の英語名が重なっている: ", k)
		} else {
			names[k] = true
		}
	}
	for s := range english {
		if !used[s] {
			t.Errorf("使われていない訳: %q", s)
		}
	}
}

func inEnglish(t *testing.T) {
	lang = "en"
	t.Cleanup(func() { lang = "ja" })
}

func TestChooseLang(t *testing.T) {
	old := langFile
	defer func() { langFile, lang = old, "ja" }()
	f := filepath.Join(t.TempDir(), "language.txt")
	langFile = func() string { return f }
	for _, x := range []struct {
		file, args, lang, rest string
		bad                    bool
	}{{"", "a --lang en b", "en", "a b", false}, {"", "--lang ja mcp", "ja", "mcp", false}, {"en", "a", "en", "a", false}, {"ja\r\n", "a", "ja", "a", false}, {"en", "a --lang ja", "ja", "a", false},
		{"", "a --lang", "", "a", true}, {"", "a --lang fr b", "", "a b", true}} {
		must(t, os.WriteFile(f, []byte(x.file), 0o644))
		rest, err := chooseLang(strings.Fields(x.args))
		if (err != nil) != x.bad || strings.Join(rest, " ") != x.rest || x.lang != "" && lang != x.lang {
			t.Error(x, lang, rest, err)
		}
	}
}

func TestEnglishNames(t *testing.T) {
	inEnglish(t)
	for b, want := range map[string]string{"head": "Head", "leftUpperArm": "Left upper arm", "rightThumbMetacarpal": "Right thumb metacarpal"} {
		if s := boneLabel(b); s != want {
			t.Error(s, want)
		}
	}
	for d := 0.; d < 360; d += 22.5 { // 画面に出した向きは、そのまま入力できる
		if v, err := parseDirs([]string{dirLabel(d)}); err != nil || v[0] != d {
			t.Error(d, dirLabel(d), v, err)
		}
	}
	if _, err := os.Stat(sample); err != nil {
		t.Skip("見本モデルがありません")
	}
	s := &session{m: open(t, sample)}
	for _, k := range []string{"Head", "head", "頭"} { // 台本の体型は、どちらの名前でも指定できる
		if _, err := s.do(`{"op":"body.set","values":{"` + k + `":1.5}}`); err != nil || s.m.bodyValue("頭") != 1.5 {
			t.Error(k, err)
		}
		_, err := s.do(`{"op":"undo"}`)
		must(t, err)
	}
	for _, x := range []string{"info", "list\",\"what\":\"body", "list\",\"what\":\"motions", "list\",\"what\":\"bones"} {
		got, err := s.do(`[{"op":"body.heads","heads":4},{"op":"` + x + `"}]`)
		must(t, err)
		var out strings.Builder
		must(t, reply(&out, got))
		if isJapanese(out.String()) {
			t.Error("日本語が残っている", out.String())
		}
	}
}
