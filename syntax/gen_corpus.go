//go:build ignore

// gen_corpus extracts official PowerShell parser test snippets from
// PowerShell/PowerShell (test/powershell/Language/Parser), evaluates them
// against both Windows PowerShell 5.1 (powershell) and PowerShell 7.x (pwsh)
// via syntax/testdata/dump_ast.ps1, and writes a dual-version golden dataset
// to syntax/testdata/official_parser_cases.json.
//
// Usage (from repo root):
//
//	go run ./syntax/gen_corpus.go
//	go run ./syntax/gen_corpus.go -src /path/to/PowerShell
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/masterkeysrd/pwsh/syntax"
)

type oracleInput struct {
	Name string `json:"name"`
	Src  string `json:"src"`
}

type oracleRedir struct {
	Stream string `json:"stream"`
	Append bool   `json:"append"`
	Merge  string `json:"merge"`
}

type oracleCommand struct {
	InvOp          string        `json:"inv_op"`
	StaticName     string        `json:"static_name"`
	IsStatic       bool          `json:"is_static"`
	HasSplat       bool          `json:"has_splat"`
	HasStopParsing bool          `json:"has_stop_parsing"`
	Redirs         []oracleRedir `json:"redirs"`
}

type oracleInvoke struct {
	Static     bool   `json:"static"`
	TargetType string `json:"target_type"`
	Member     string `json:"member"`
	ArgCount   int    `json:"arg_count"`
}

type oracleResult struct {
	Name     string          `json:"name"`
	OK       bool            `json:"ok"`
	ErrorIDs []string        `json:"error_ids"`
	Commands []oracleCommand `json:"commands"`
	Invokes  []oracleInvoke  `json:"invokes"`
}

type goldenSummary struct {
	OK       bool            `json:"ok"`
	ErrorIDs []string        `json:"error_ids,omitempty"`
	Commands []oracleCommand `json:"commands"`
	Invokes  []oracleInvoke  `json:"invokes"`
}

type goldenCase struct {
	Name string         `json:"name"`
	Src  string         `json:"src"`
	PS51 *goldenSummary `json:"ps51,omitempty"`
	PS7  *goldenSummary `json:"ps7,omitempty"`
}

type goldenFile struct {
	Source         string       `json:"source"`
	UpstreamCommit string       `json:"upstream_commit,omitempty"`
	PS51Version    string       `json:"ps51_version,omitempty"`
	PS7Version     string       `json:"ps7_version,omitempty"`
	Cases          []goldenCase `json:"cases"`
}

// semanticOnlyErrors are post-parse / type-resolution / semantic diagnostics that
// PowerShell's Parser.ParseInput emits even when the script is syntactically valid.
// Cases whose ONLY errors are in this set are excluded from pure-syntax golden checks.
var semanticOnlyErrors = map[string]bool{
	"TypeNotFound":                             true,
	"SubtypeCycle":                             true,
	"MemberAlreadyDefined":                     true,
	"MemberAlreadyDefinedInClass":              true,
	"MethodNotFound":                           true,
	"BaseClassNotFound":                        true,
	"InvalidBaseClass":                         true,
	"InterfaceNotImplemented":                  true,
	"CantConvertWithDotNetType":                true,
	"CmdletNotInAllowedListForDataSection":     true,
	"DuplicateFlowControlLabel":                true,
	"InvalidAttributeArgument":                 true,
	"DuplicateNamedArgument":                   true,
	"InvalidFunctionParameter":                 true,
	"WorkflowNotSupportedInPowerShellCore":     true,
	"ParallelNotSupportedInPowerShell":         true,
	"UsingMustBeAtStartOfScript":               true,
	"StaticMemberCannotBeAccessed":             true,
	"ConstructorCantHaveReturnType":            true,
	"StaticConstructorCantHaveParameters":      true,
	"InvalidValueForEnum":                      true,
	"InvalidEnumBaseType":                      true,
	"DuplicateEnumLabel":                       true,
	"DuplicateTypeDefinition":                  true,
	"ParameterNotFound":                        true,
	"ReturnStatementNotSupported":              true,
	"ThisNotValidInStaticMethod":               true,
	"CantUseUsingExpressionWithoutRemote":      true,
	"BaseMethodCallMustBeFirstStatement":       true,
	"MissingReturnStatement":                   true,
	"NotAllCodePathsReturnValue":               true,
	"MethodHasTooManyParameters":               true,
	"DuplicateParameter":                       true,
	"VariableNotLocal":                         true,
	"ReadOnlyProperty":                         true,
	"InvalidLeftHandSide":                      true,
	"AssignmentTargetMustBeVariableOrProp":     true,
	"DynamicKeywordNotSupported":               true,
	"RequiresRestriction":                      true,
	"FileNotFound":                             true,
	"ModuleNotFound":                           true,
	"AssemblyNotFound":                         true,
	"ExperimentalFeatureNotEnabled":            true,
	"FeatureNotEnabled":                        true,
	"VoidMethodHasReturn":                      true,
	"NonStaticMemberAccessInStaticMember":      true,
	"ReferenceNeedsToBeByItselfInTypeSequence": true,
	"ErrorLoadingAssembly":                     true,
	"CannotLoadAssemblyFromUncPath":            true,
	"CannotLoadAssemblyWithUriSchema":          true,
	"BadNumericConstant":                       true,
}

func hasOnlySemanticErrors(ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if !semanticOnlyErrors[id] {
			return false
		}
	}
	return true
}

func main() {
	srcDir := flag.String("src", "", "path to PowerShell/PowerShell checkout (if empty, sparse-clones into a temp dir)")
	outPath := flag.String("out", filepath.Join("syntax", "testdata", "official_parser_cases.json"), "output golden JSON path")
	dumpScript := flag.String("dump", filepath.Join("syntax", "testdata", "dump_ast.ps1"), "path to dump_ast.ps1")
	maxCases := flag.Int("max", 0, "optional cap on number of emitted cases (0 = all)")
	strictDogfood := flag.Bool("strict-dogfood", false, "exit non-zero if any upstream .Tests.ps1 file fails to parse in syntax")
	flag.Parse()

	repoDir := *srcDir
	if repoDir == "" {
		tmp, err := os.MkdirTemp("", "pwsh-upstream-*")
		if err != nil {
			log.Fatalf("create temp dir: %v", err)
		}
		defer os.RemoveAll(tmp)
		repoDir = tmp
		log.Printf("sparse-cloning PowerShell/PowerShell test/powershell/Language/Parser into %s...", repoDir)
		runCmd("", "git", "clone", "--depth", "1", "--filter=blob:none", "--sparse", "https://github.com/PowerShell/PowerShell.git", repoDir)
		runCmd(repoDir, "git", "sparse-checkout", "set", "test/powershell/Language/Parser")
	}

	upstreamCommit := gitHeadCommit(repoDir)

	parserTestDir := filepath.Join(repoDir, "test", "powershell", "Language", "Parser")
	if _, err := os.Stat(parserTestDir); err != nil {
		// Allow passing the Parser directory directly.
		parserTestDir = repoDir
	}

	snippets, parseFails := extractParserSnippets(parserTestDir)
	log.Printf("extracted %d unique snippets from %s (dogfood parse failures on .Tests.ps1: %d)", len(snippets), parserTestDir, parseFails)
	if *strictDogfood && parseFails > 0 {
		log.Fatalf("strict-dogfood failed: %d upstream .Tests.ps1 file(s) failed to parse", parseFails)
	}
	if len(snippets) == 0 {
		log.Fatal("no snippets extracted")
	}

	if *maxCases > 0 && len(snippets) > *maxCases {
		snippets = snippets[:*maxCases]
	}

	inputs := make([]oracleInput, len(snippets))
	for i, s := range snippets {
		sum := sha256.Sum256([]byte(s))
		inputs[i] = oracleInput{
			Name: fmt.Sprintf("ps_%04d_%s", i+1, hex.EncodeToString(sum[:4])),
			Src:  s,
		}
	}

	absDump, err := filepath.Abs(*dumpScript)
	if err != nil {
		log.Fatalf("abs dump script: %v", err)
	}

	var ps51Res, ps7Res []oracleResult
	var ps51Ver, ps7Ver string

	if bin, err := exec.LookPath("powershell"); err == nil {
		ps51Ver = shellVersion(bin)
		log.Printf("running Windows PowerShell %s oracle on %d snippets...", ps51Ver, len(inputs))
		ps51Res = runOracle(bin, absDump, inputs)
	}
	if bin, err := exec.LookPath("pwsh"); err == nil {
		ps7Ver = shellVersion(bin)
		log.Printf("running PowerShell %s oracle on %d snippets...", ps7Ver, len(inputs))
		ps7Res = runOracle(bin, absDump, inputs)
	}
	if ps51Res == nil && ps7Res == nil {
		log.Fatal("neither powershell nor pwsh found on PATH")
	}

	var cases []goldenCase
	skippedSemantic := 0
	for i, inp := range inputs {
		if ps51Res != nil && hasOnlySemanticErrors(ps51Res[i].ErrorIDs) {
			skippedSemantic++
			continue
		}
		if ps7Res != nil && hasOnlySemanticErrors(ps7Res[i].ErrorIDs) {
			skippedSemantic++
			continue
		}
		gc := goldenCase{
			Name: inp.Name,
			Src:  inp.Src,
		}
		if ps51Res != nil {
			gc.PS51 = toGoldenSummary(ps51Res[i])
		}
		if ps7Res != nil {
			gc.PS7 = toGoldenSummary(ps7Res[i])
		}
		cases = append(cases, gc)
	}

	gf := goldenFile{
		Source:         "PowerShell/PowerShell (test/powershell/Language/Parser)",
		UpstreamCommit: upstreamCommit,
		PS51Version:    ps51Ver,
		PS7Version:     ps7Ver,
		Cases:          cases,
	}

	data, err := json.MarshalIndent(gf, "", "  ")
	if err != nil {
		log.Fatalf("marshal golden json: %v", err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		log.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		log.Fatalf("write %s: %v", *outPath, err)
	}
	log.Printf("wrote %d cases (%d semantic-only skipped) to %s (%.1f KB)", len(cases), skippedSemantic, *outPath, float64(len(data))/1024)
}

func extractParserSnippets(root string) ([]string, int) {
	seen := map[string]struct{}{}
	p := syntax.NewParser(syntax.Variant(syntax.LangPS74))
	parseFails := 0

	scriptKeys := map[string]bool{
		"script": true, "code": true, "input": true, "command": true,
		"expression": true, "expr": true, "source": true, "src": true,
		"scripttext": true, "test": true, "case": true, "str": true,
		"line": true, "statement": true, "snippet": true,
	}

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(path), ".ps1") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		src := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
		sb, perr := p.ParseString(src, filepath.Base(path))
		if perr != nil {
			parseFails++
			log.Printf("  [dogfood parse fail] %s: %v", filepath.Base(path), perr)
		}
		if sb == nil {
			return nil
		}

		addSnippet := func(s string) {
			s = strings.TrimSpace(s)
			if len(s) == 0 || len(s) > 2048 {
				return
			}
			// Skip strings that are obviously single error-id names or paths.
			if !strings.ContainsAny(s, " \t\n;|$@(){}[]\"'`-+=.,><") {
				return
			}
			seen[s] = struct{}{}
		}

		syntax.Walk(sb, func(n syntax.Node) bool {
			switch v := n.(type) {
			case *syntax.InvokeMemberExpr:
				if m, ok := v.StaticMemberName(); ok && strings.EqualFold(m, "ParseInput") && len(v.Args) >= 1 {
					if s, ok := syntax.StaticValue(v.Args[0]); ok {
						addSnippet(s)
					}
				}
			case *syntax.Command:
				name, ok := v.StaticName()
				if !ok {
					return true
				}
				lower := strings.ToLower(name)
				if lower == "get-parseresults" || lower == "test-error" || lower == "get-ast" || lower == "test-parseerror" {
					for i := 1; i < len(v.Elements); i++ {
						if _, isParam := v.Elements[i].(*syntax.CommandParameter); isParam {
							continue
						}
						if s, ok := syntax.StaticValue(v.Elements[i]); ok {
							addSnippet(s)
							break
						}
					}
				}
			case *syntax.HashtableEntry:
				k, ok := syntax.StaticValue(v.Key)
				if !ok || !scriptKeys[strings.ToLower(k)] {
					return true
				}
				if pipe, ok := v.Value.(*syntax.Pipeline); ok && len(pipe.Elements) == 1 {
					if ce, ok := pipe.Elements[0].(*syntax.CommandExpr); ok {
						if s, ok := syntax.StaticValue(ce.Expr); ok {
							addSnippet(s)
						}
					}
				}
			}
			return true
		})
		return nil
	})

	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, parseFails
}

func toGoldenSummary(r oracleResult) *goldenSummary {
	cmds := r.Commands
	if cmds == nil {
		cmds = []oracleCommand{}
	}
	for i := range cmds {
		if cmds[i].Redirs == nil {
			cmds[i].Redirs = []oracleRedir{}
		}
		sortRedirs(cmds[i].Redirs)
	}
	invs := r.Invokes
	if invs == nil {
		invs = []oracleInvoke{}
	}
	return &goldenSummary{
		OK:       r.OK,
		ErrorIDs: r.ErrorIDs,
		Commands: cmds,
		Invokes:  invs,
	}
}

func sortRedirs(rs []oracleRedir) {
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

func runOracle(shellBin, dumpScript string, inputs []oracleInput) []oracleResult {
	tmpDir, err := os.MkdirTemp("", "pwsh-gen-oracle-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "in.json")
	outPath := filepath.Join(tmpDir, "out.json")
	inBytes, _ := json.Marshal(inputs)
	if err := os.WriteFile(inPath, inBytes, 0o600); err != nil {
		log.Fatal(err)
	}

	cmd := exec.Command(shellBin, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", dumpScript, "-InputFile", inPath, "-OutputFile", outPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Fatalf("oracle %s failed: %v\n%s", shellBin, err, string(out))
	}

	outBytes, err := os.ReadFile(outPath)
	if err != nil {
		log.Fatal(err)
	}
	var res []oracleResult
	if err := json.Unmarshal(outBytes, &res); err != nil {
		var single oracleResult
		if err2 := json.Unmarshal(outBytes, &single); err2 != nil {
			log.Fatalf("unmarshal oracle output: %v", err)
		}
		res = []oracleResult{single}
	}
	return res
}

func shellVersion(bin string) string {
	out, err := exec.Command(bin, "-NoProfile", "-NonInteractive", "-Command", "$PSVersionTable.PSVersion.ToString()").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitHeadCommit(dir string) string {
	c := exec.Command("git", "rev-parse", "HEAD")
	c.Dir = dir
	out, err := c.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func runCmd(dir, name string, args ...string) {
	c := exec.Command(name, args...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		log.Fatalf("%s %v failed: %v\n%s", name, args, err, string(out))
	}
}
