package main

// AI エージェントから使う口。MCP (Model Context Protocol) のサーバーを標準入出力で動かす

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"slices"
)

var mcpVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema obj    `json:"inputSchema"`
	Annotations obj    `json:"annotations"`
	op          string // 1 つの命令にそのまま渡すもの。空なら commands を実行する
	kinds       []int
}

func mcpTools() []tool {
	schema := func(required []string, p obj) obj {
		return obj{"type": "object", "properties": p, "required": required, "additionalProperties": false}
	}
	kind := func(t string) obj { return obj{"type": t} }
	numbers := func(n int) obj { return obj{"type": "array", "items": kind("number"), "minItems": n, "maxItems": n} }
	batch := func(kinds ...int) obj {
		var names []string
		for _, c := range commands {
			if slices.Contains(kinds, c.kind) {
				names = append(names, c.name)
			}
		}
		return schema([]string{"commands"}, obj{"commands": obj{"type": "array", "minItems": 1, "items": obj{
			"type": "object", "properties": obj{"op": obj{"type": "string", "enum": names}}, "required": []string{"op"}, "additionalProperties": true}}})
	}
	doc := func(op string) string { c, _ := findCommand(op); return c.doc }
	read, write := obj{"readOnlyHint": true}, obj{"readOnlyHint": false, "destructiveHint": false}
	return []tool{
		{Name: "vrm_open", Description: doc("open") + "。返り値はモデルの概要", Annotations: read, op: "open",
			InputSchema: schema([]string{"path"}, obj{"path": kind("string"), "discard": kind("boolean")})},
		{Name: "vrm_inspect", Description: "開いている VRM を調べる。commands は {\"op\": 命令, ...} の配列。\n" + scriptRules + "\n\n命令:\n" + commandHelp(kindView),
			Annotations: read, kinds: []int{kindView}, InputSchema: batch(kindView)},
		{Name: "vrm_edit", Description: "開いている VRM を編集する。commands は {\"op\": 命令, ...} の配列で、順に実行する。1 つでも失敗するとモデルへの変更をすべて取り消す。ファイルには vrm_save まで書かない。編集したら vrm_render で確かめること。\n" +
			scriptRules + "\n\n命令:\n" + commandHelp(kindEdit, kindFile), Annotations: write, kinds: []int{kindEdit, kindFile}, InputSchema: batch(kindEdit, kindFile)},
		{Name: "vrm_render", Description: doc("render") + "。path を省略すると画像を返すだけ", Annotations: write, op: "render",
			InputSchema: schema([]string{}, obj{"path": kind("string"), "overwrite": kind("boolean"), "az": obj{"type": "array", "items": kind("number"), "maxItems": 8},
				"elev": kind("number"), "focus": kind("string"), "height": kind("number"), "target": numbers(3), "size": obj{"type": "array", "items": kind("integer"), "minItems": 2, "maxItems": 2},
				"style": obj{"type": "string", "enum": []string{"mtoon", "texture", "sprite"}}, "outline": kind("boolean"), "perspective": kind("boolean"), "background": kind("string")})},
		{Name: "vrm_undo", Description: doc("undo"), Annotations: write, op: "undo", InputSchema: schema([]string{}, obj{"steps": obj{"type": "integer", "minimum": 1}})},
		{Name: "vrm_save", Description: doc("save"), Annotations: obj{"readOnlyHint": false, "destructiveHint": true}, op: "save",
			InputSchema: schema([]string{"path"}, obj{"path": kind("string"), "overwrite": kind("boolean")})},
	}
}

func (s *session) callTool(t tool, args json.RawMessage) ([]any, error) {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if t.op != "" {
		var p map[string]json.RawMessage
		if err := json.Unmarshal(args, &p); err != nil {
			return nil, err
		}
		p["op"], _ = json.Marshal(t.op)
		one, _ := json.Marshal(p)
		return s.run([]json.RawMessage{one})
	}
	var p struct{ Commands []json.RawMessage }
	if err := json.Unmarshal(args, &p); err != nil {
		return nil, err
	}
	if len(p.Commands) == 0 {
		return nil, errors.New("commands がありません")
	}
	return s.run(p.Commands, t.kinds...)
}

func runMCP(in io.Reader, out io.Writer) error {
	s, tools := &session{}, mcpTools()
	text := func(v any) obj {
		b, ok := v.(string)
		if !ok {
			j, _ := json.Marshal(v)
			b = string(j)
		}
		return obj{"type": "text", "text": b}
	}
	return eachLine(in, s, func(line []byte) error {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		fail := func(code int, message string) error {
			id := q.ID
			if id == nil {
				id = json.RawMessage("null")
			}
			return reply(out, obj{"jsonrpc": "2.0", "id": id, "error": obj{"code": code, "message": message}})
		}
		if !json.Valid(line) {
			return fail(-32700, "Parse error")
		}
		if json.Unmarshal(line, &q) != nil || q.Method == "" && q.ID == nil {
			return fail(-32600, "Invalid Request")
		}
		if q.ID == nil || q.Method == "" { // 通知と、こちらへの返事には答えない
			return nil
		}
		answer := func(v any) error { return reply(out, obj{"jsonrpc": "2.0", "id": q.ID, "result": v}) }
		switch q.Method {
		case "initialize":
			var p struct{ ProtocolVersion string }
			json.Unmarshal(q.Params, &p)
			v := mcpVersions[0]
			if slices.Contains(mcpVersions, p.ProtocolVersion) {
				v = p.ProtocolVersion
			}
			return answer(obj{"protocolVersion": v, "capabilities": obj{"tools": obj{}}, "serverInfo": obj{"name": "vrmdot", "version": "0.0.3"},
				"instructions": "VRM (3D アバター) を編集する。vrm_open → vrm_inspect で名前や位置を調べる → vrm_edit → vrm_render で見て確かめる → vrm_save (別名で) の順に使う。"})
		case "ping":
			return answer(obj{})
		case "tools/list":
			return answer(obj{"tools": tools})
		case "tools/call":
			var p struct {
				Name      string
				Arguments json.RawMessage
			}
			if err := json.Unmarshal(q.Params, &p); err != nil {
				return fail(-32602, err.Error())
			}
			i := slices.IndexFunc(tools, func(t tool) bool { return t.Name == p.Name })
			if i < 0 {
				return fail(-32602, "Unknown tool: "+p.Name)
			}
			got, err := s.callTool(tools[i], p.Arguments)
			if err != nil {
				return answer(obj{"content": []any{text(err.Error())}, "isError": true})
			}
			content := []any{}
			for _, x := range got {
				content = append(content, text(x))
				if im, ok := x.(picture); ok {
					content = append(content, obj{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(im.png)})
				}
			}
			return answer(obj{"content": content})
		}
		return fail(-32601, "Method not found: "+q.Method)
	})
}
