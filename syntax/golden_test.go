package syntax

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

type goldenRedir struct {
	Stream string `json:"stream"`
	Append bool   `json:"append"`
	Merge  string `json:"merge"`
}

type goldenCommand struct {
	InvOp          string        `json:"inv_op"`
	StaticName     string        `json:"static_name"`
	IsStatic       bool          `json:"is_static"`
	HasSplat       bool          `json:"has_splat"`
	HasStopParsing bool          `json:"has_stop_parsing"`
	Redirs         []goldenRedir `json:"redirs"`
}

type goldenInvoke struct {
	Static     bool   `json:"static"`
	TargetType string `json:"target_type"`
	Member     string `json:"member"`
	ArgCount   int    `json:"arg_count"`
}

type goldenSummary struct {
	OK       bool            `json:"ok"`
	ErrorIDs []string        `json:"error_ids,omitempty"`
	Commands []goldenCommand `json:"commands"`
	Invokes  []goldenInvoke  `json:"invokes"`
}

type goldenCase struct {
	Name string         `json:"name"`
	Src  string         `json:"src"`
	PS51 *goldenSummary `json:"ps51,omitempty"`
	PS7  *goldenSummary `json:"ps7,omitempty"`
}

type goldenFile struct {
	Source      string       `json:"source"`
	PS51Version string       `json:"ps51_version,omitempty"`
	PS7Version  string       `json:"ps7_version,omitempty"`
	Cases       []goldenCase `json:"cases"`
}

func summarizeForGolden(sb *ScriptBlock, parseErr error) goldenSummary {
	res := goldenSummary{
		OK:       parseErr == nil,
		Commands: []goldenCommand{},
		Invokes:  []goldenInvoke{},
	}
	if sb == nil {
		return res
	}
	Walk(sb, func(n Node) bool {
		switch node := n.(type) {
		case *Command:
			staticName, isStatic := node.StaticName()
			redirs := make([]goldenRedir, 0, len(node.Redirections))
			for _, r := range node.Redirections {
				redirs = append(redirs, goldenRedir{
					Stream: r.Stream.String(),
					Append: r.Append,
					Merge:  r.MergeTarget.String(),
				})
			}
			sortGoldenRedirs(redirs)
			res.Commands = append(res.Commands, goldenCommand{
				InvOp:          node.InvocationOp.String(),
				StaticName:     staticName,
				IsStatic:       isStatic,
				HasSplat:       node.HasSplat(),
				HasStopParsing: node.HasStopParsing(),
				Redirs:         redirs,
			})
		case *InvokeMemberExpr:
			targetType, _ := node.StaticTargetType()
			memberName := ""
			if s, ok := node.StaticMemberName(); ok {
				if _, isBW := node.Member.(*BareWord); isBW {
					memberName = s
				} else if _, isSL := node.Member.(*StringLit); isSL {
					memberName = s
				}
			}
			res.Invokes = append(res.Invokes, goldenInvoke{
				Static:     node.IsStatic(),
				TargetType: targetType,
				Member:     memberName,
				ArgCount:   len(node.Args),
			})
		}
		return true
	})
	return res
}

func sortGoldenRedirs(rs []goldenRedir) {
	sort.Slice(rs, func(a, b int) bool {
		if rs[a].Stream != rs[b].Stream {
			return rs[a].Stream < rs[b].Stream
		}
		if rs[a].Merge != rs[b].Merge {
			return rs[a].Merge < rs[b].Merge
		}
		return !rs[a].Append && rs[b].Append
	})
}

func TestOfficialCorpusGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "official_parser_cases.json"))
	if err != nil {
		t.Fatalf("read official_parser_cases.json: %v", err)
	}
	var gf goldenFile
	if err := json.Unmarshal(raw, &gf); err != nil {
		t.Fatalf("unmarshal official_parser_cases.json: %v", err)
	}
	if len(gf.Cases) == 0 {
		t.Fatal("official_parser_cases.json contains no cases")
	}

	type target struct {
		name    string
		variant LangVariant
		pick    func(goldenCase) *goldenSummary
	}
	targets := []target{
		{name: "PS5.1", variant: LangPS51, pick: func(c goldenCase) *goldenSummary { return c.PS51 }},
		{name: "PS7", variant: LangPS74, pick: func(c goldenCase) *goldenSummary { return c.PS7 }},
	}

	for _, tgt := range targets {
		t.Run(tgt.name, func(t *testing.T) {
			p := NewParser(Variant(tgt.variant))
			for _, tc := range gf.Cases {
				exp := tgt.pick(tc)
				if exp == nil {
					continue
				}
				t.Run(tc.Name, func(t *testing.T) {
					sb, perr := p.ParseString(tc.Src, tc.Name+".ps1")
					got := summarizeForGolden(sb, perr)

					if got.OK != exp.OK {
						t.Fatalf("OK mismatch for %q:\n  go:     ok=%v err=%v\n  golden: ok=%v error_ids=%v",
							tc.Src, got.OK, perr, exp.OK, exp.ErrorIDs)
					}
					if !exp.OK {
						return
					}

					expCmds := exp.Commands
					if expCmds == nil {
						expCmds = []goldenCommand{}
					}
					for i := range expCmds {
						if expCmds[i].Redirs == nil {
							expCmds[i].Redirs = []goldenRedir{}
						}
						sortGoldenRedirs(expCmds[i].Redirs)
					}
					expInvs := exp.Invokes
					if expInvs == nil {
						expInvs = []goldenInvoke{}
					}

					if !reflect.DeepEqual(got.Commands, expCmds) {
						t.Fatalf("Commands mismatch for %q:\n  go:     %+v\n  golden: %+v",
							tc.Src, got.Commands, expCmds)
					}
					if !reflect.DeepEqual(got.Invokes, expInvs) {
						t.Fatalf("Invokes mismatch for %q:\n  go:     %+v\n  golden: %+v",
							tc.Src, got.Invokes, expInvs)
					}
				})
			}
		})
	}
}
