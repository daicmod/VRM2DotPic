package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInputs(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "sub"), 0o755)
	for _, n := range []string{"a.vrm", "B.VRM", "memo.txt", "sub/a.vrm"} {
		os.WriteFile(filepath.Join(d, n), nil, 0o644)
	}
	a, b, sub, out := filepath.Join(d, "a.vrm"), filepath.Join(d, "B.VRM"), filepath.Join(d, "sub", "a.vrm"), filepath.Join(d, "out")
	for _, c := range []struct {
		in    []string
		want  []string
		batch bool
	}{
		{[]string{a}, []string{a}, false},
		{[]string{a, b}, []string{a, b}, true},
		{[]string{d}, []string{b, a}, true},
		{[]string{filepath.Join(d, "*.vrm"), a}, []string{b, a}, true}, // 重複は 1 回だけ
		{[]string{filepath.Join(d, "sub")}, []string{sub}, true},
	} {
		x, err := parse(append(c.in, out))
		if err != nil || !slices.Equal(x.inputs, c.want) || x.batch != c.batch || x.out != out {
			t.Errorf("%v -> %v batch=%v err=%v", c.in, x.inputs, x.batch, err)
		}
	}
	for _, bad := range [][]string{{a}, {a, b}, {filepath.Join(d, "*.zip"), out}, {a, filepath.Join(d, "memo.txt")}, {a, out, "--sizes", "50"}} {
		if _, err := parse(bad); err == nil { // {a, b} は出力先の書き忘れ
			t.Errorf("エラーになるべき: %v", bad)
		}
	}
}

func TestOutputDirsDoNotCollide(t *testing.T) {
	got := outputDirs([]string{"x/a.vrm", "y/A.vrm", "a_2.vrm", "z/a.vrm"}, "o")
	seen := map[string]bool{}
	for _, g := range got {
		if seen[g] {
			t.Fatalf("重複: %v", got)
		}
		seen[g] = true
	}
}
