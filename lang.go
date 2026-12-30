package main

// 表示する言語。画面・コマンド・台本・MCP の文は、日本語の原文を T に通して表示する

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var lang = "ja"

// 原文に合う訳。## から後ろは、同じ原文を場所ごとに訳し分けるための印で、表示しない
func T(s string) string {
	if lang == "en" {
		if t, ok := english[s]; ok {
			return t
		}
	}
	s, _, _ = strings.Cut(s, "##")
	return s
}

// 命令の説明。訳は長い原文の代わりに命令の名前で引く
func (c command) help() string {
	if t, ok := english["doc "+c.name]; ok && lang == "en" {
		return t
	}
	return c.doc
}

// 画面で選んだ言語を覚えておくファイル
var langFile = func() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "VRM2DotPic", "language.txt")
}

// --lang の指定、画面で選んだもの、Windows の表示言語の順に決める。--lang を除いた引数を返す
func chooseLang(args []string) (rest []string, err error) {
	lang = "en"
	if id, _, _ := kernel.NewProc("GetUserDefaultUILanguage").Call(); id&0x3FF == 0x11 {
		lang = "ja"
	}
	if b, err := os.ReadFile(langFile()); err == nil {
		if s := strings.TrimSpace(string(b)); s == "ja" || s == "en" {
			lang = s
		}
	}
	for i := 0; i < len(args); i++ {
		if args[i] != "--lang" {
			rest = append(rest, args[i])
			continue
		}
		if i++; i == len(args) || args[i] != "ja" && args[i] != "en" {
			err = errors.New(T("--lang は ja か en で指定してください"))
		} else {
			lang = args[i]
		}
	}
	return
}

func uiFont() string {
	if lang == "ja" {
		return "Yu Gothic UI"
	}
	return "Segoe UI"
}

func (a *app) switchLang(to string) {
	a.later(func() {
		if lang == to {
			return
		}
		lang = to
		a.u.k = 0 // 文字の画像を作り直す
		a.status, a.message = T(firstStatus), ""
		f := langFile()
		err := os.MkdirAll(filepath.Dir(f), 0o755)
		if err == nil {
			err = os.WriteFile(f, []byte(to), 0o644)
		}
		if err != nil {
			a.say(T("言語の設定を保存できませんでした: ") + err.Error())
		}
	})
}

const firstStatus = "表示中の体型・色・表情がそのまま反映されます"
