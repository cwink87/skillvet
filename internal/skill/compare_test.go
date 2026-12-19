package skill_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwink87/skillvet/internal/skill"
)

func compareOpts(baseURL string) skill.CompareOptions {
	return skill.CompareOptions{
		BaseURL: baseURL,
		Model:   "test-model",
		Timeout: 5 * time.Second,
	}
}

func compareSkill(t *testing.T, name, body string) string {
	t.Helper()
	return makeSkill(t, name, "---\nname: "+name+"\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\n"+body)
}

func compareJudgeContent(winner, reason, evidence string) string {
	data, _ := json.Marshal(map[string]any{"winner": winner, "reason": reason, "evidence": evidence})
	return string(data)
}

func writeCompareManifest(t *testing.T, currentDir, manifest string) {
	t.Helper()
	writeEvalManifest(t, currentDir, manifest)
}

func TestM1_Compare_PrerequisitesAndManifest(t *testing.T) {
	cur := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
	base := compareSkill(t, "base-skill", "BASELINE_BODY\n")

	t.Run("missing current or baseline", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing")
		res := skill.Compare(missing, base, compareOpts("http://127.0.0.1:1"))
		if res.Error == "" || !strings.Contains(res.Error, "does not exist") {
			t.Fatalf("expected current missing error, got %q", res.Error)
		}
		res = skill.Compare(cur, missing, compareOpts("http://127.0.0.1:1"))
		if res.Error == "" || !strings.Contains(res.Error, "does not exist") {
			t.Fatalf("expected baseline missing error, got %q", res.Error)
		}
	})

	t.Run("not a directory and unparseable frontmatter", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "file")
		writeFile(t, file, "x")
		if res := skill.Compare(file, base, compareOpts("http://127.0.0.1:1")); !strings.Contains(res.Error, "not a directory") {
			t.Fatalf("expected not-a-directory error, got %q", res.Error)
		}
		bad := makeSkill(t, "bad-skill", "---\nname: [bad\n---\nBody\n")
		if res := skill.Compare(cur, bad, compareOpts("http://127.0.0.1:1")); !strings.Contains(res.Error, "invalid YAML") {
			t.Fatalf("expected baseline YAML error, got %q", res.Error)
		}
	})

	t.Run("field errors do not block and default manifest from current", func(t *testing.T) {
		cur2 := makeSkill(t, "cur-skill", "---\nname: wrong-name\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nCURRENT_BODY\n")
		base2 := makeSkill(t, "base-skill", "---\nname: base-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":     "case1",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1:
				return http.StatusOK, chatEnvelope("ok")
			case 2:
				return http.StatusOK, chatEnvelope("ok")
			default:
				return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "both ok"))
			}
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].Winner != "tie" {
			t.Fatalf("field errors must not block compare: %+v", res)
		}
	})

	t.Run("missing manifest and --evals override", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "both ok"))
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		if res.Error == "" || !strings.Contains(strings.ToLower(res.Error), "manifest") {
			t.Fatalf("expected missing manifest error, got %q", res.Error)
		}
		assertEvalNoCalls(t, server)

		override := filepath.Join(t.TempDir(), "custom.json")
		writeFile(t, override, evalManifestJSON(map[string]any{
			"id":     "override",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, chatEnvelope("ok")
			default:
				return http.StatusOK, chatEnvelope(compareJudgeContent("A", "better", "evidence"))
			}
		})
		opts := compareOpts(server2.URL)
		opts.EvalsPath = override
		res = skill.Compare(cur2, base2, opts)
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].ID != "override" || res.Cases[0].Winner != "current" {
			t.Fatalf("unexpected override result: %+v", res)
		}
	})

	t.Run("invalid manifest JSON", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, `{}`)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "both ok"))
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		if res.Error == "" || len(res.Cases) != 0 {
			t.Fatalf("expected manifest error with no cases: %+v", res)
		}
		assertEvalNoCalls(t, server)
	})
}

func TestM2_M3_Compare_ExecutionAndAssertions(t *testing.T) {
	cur := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
	base := compareSkill(t, "base-skill", "BASELINE_BODY\n")

	t.Run("execution order, bundles, assertions, and metrics", func(t *testing.T) {
		writeCompareManifest(t, cur, evalManifestJSON(map[string]any{
			"id":     "case1",
			"prompt": "Do task",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1:
				return http.StatusOK, chatEnvelopeUsage("ok current", 1, 2, 3)
			case 2:
				return http.StatusOK, chatEnvelopeUsage("no baseline", 4, 5, 9)
			default:
				return http.StatusOK, chatEnvelope(compareJudgeContent("A", "current better", "current matches"))
			}
		})
		res := skill.Compare(cur, base, compareOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 {
			t.Fatalf("unexpected result: %+v", res)
		}
		c := res.Cases[0]
		if c.Error != "" || c.Winner != "current" || c.Reason != "current better" || c.Evidence != "current matches" {
			t.Fatalf("unexpected case: %+v", c)
		}
		if !c.Current.Passed || c.Current.Output != "ok current" || len(c.Current.Assertions) != 1 || !c.Current.Assertions[0].Passed || c.Current.Usage.TotalTokens != 3 || c.Current.DurationMS < 0 {
			t.Fatalf("unexpected current side: %+v", c.Current)
		}
		if c.Baseline.Passed || c.Baseline.Output != "no baseline" || len(c.Baseline.Assertions) != 1 || c.Baseline.Assertions[0].Passed || c.Baseline.Usage.TotalTokens != 9 || c.Baseline.DurationMS < 0 {
			t.Fatalf("unexpected baseline side: %+v", c.Baseline)
		}
		if server.Calls != 3 {
			t.Fatalf("expected 3 calls, got %d", server.Calls)
		}
		if !strings.Contains(server.Requests[0].Messages[0].Content, "CURRENT_BODY") {
			t.Fatalf("current request missing current bundle")
		}
		if !strings.Contains(server.Requests[1].Messages[0].Content, "BASELINE_BODY") {
			t.Fatalf("baseline request missing baseline bundle")
		}
		if strings.Contains(server.Requests[0].Messages[0].Content, "BASELINE_BODY") || strings.Contains(server.Requests[1].Messages[0].Content, "CURRENT_BODY") {
			t.Fatalf("skill bundles leaked across sides")
		}
		if server.Requests[0].Messages[1].Content != server.Requests[1].Messages[1].Content {
			t.Fatalf("sides must receive same user message")
		}
		if res.Summary.TotalCases != 1 || res.Summary.CurrentWins != 1 || res.Summary.BaselineWins != 0 || res.Summary.Ties != 0 || res.Summary.ErrorCases != 0 {
			t.Fatalf("unexpected summary: %+v", res.Summary)
		}
	})

	t.Run("execution error on either side skips judge", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":     "err",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusInternalServerError, "boom"
			}
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		c := res.Cases[0]
		if c.Error == "" || c.Winner != "" || c.Reason != "" || c.Evidence != "" {
			t.Fatalf("expected compare execution error: %+v", c)
		}
		if server.Calls != 2 {
			t.Fatalf("judge must be skipped on execution error; got %d calls", server.Calls)
		}
		if res.Summary.ErrorCases != 1 || res.Summary.CurrentWins != 0 || res.Summary.BaselineWins != 0 || res.Summary.Ties != 0 {
			t.Fatalf("unexpected summary: %+v", res.Summary)
		}
	})

	t.Run("verify fields are ignored by compare", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":     "verify-ignored",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"verify": []string{"sh", "-c", "exit 1"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, chatEnvelope("ok")
			default:
				return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "both ok"))
			}
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].Error != "" || res.Cases[0].Winner != "tie" {
			t.Fatalf("verify must be ignored by compare: %+v", res)
		}
	})

	t.Run("input file errors are case errors", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":     "missing-input",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"input_files": []string{"missing.txt"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].Error == "" {
			t.Fatalf("expected input file case error: %+v", res)
		}
		if res.Summary.ErrorCases != 1 {
			t.Fatalf("expected one error case: %+v", res.Summary)
		}
		assertEvalNoCalls(t, server)
	})
}

func TestM4_M5_Compare_BlindJudgeAndSummary(t *testing.T) {
	cur := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
	base := compareSkill(t, "base-skill", "BASELINE_BODY\n")

	t.Run("parity labels map winners and hide version identity", func(t *testing.T) {
		writeCompareManifest(t, cur, evalManifestJSON(
			map[string]any{
				"id":     "even-case",
				"prompt": "Prompt one",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
			map[string]any{
				"id":     "odd-case",
				"prompt": "Prompt two",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
		))
		// Case 0: current output "cur0", baseline "base0"; judge returns A -> current.
		// Case 1: current output "cur1", baseline "base1"; judge returns A -> baseline (odd swap).
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1:
				return http.StatusOK, chatEnvelope("cur0")
			case 2:
				return http.StatusOK, chatEnvelope("base0")
			case 3:
				return http.StatusOK, chatEnvelope(compareJudgeContent("A", "A better", "A evidence"))
			case 4:
				return http.StatusOK, chatEnvelope("cur1")
			case 5:
				return http.StatusOK, chatEnvelope("base1")
			default:
				return http.StatusOK, chatEnvelope(compareJudgeContent("A", "A better", "A evidence"))
			}
		})
		res := skill.Compare(cur, base, compareOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 2 {
			t.Fatalf("unexpected result: %+v", res)
		}
		if res.Cases[0].Winner != "current" {
			t.Fatalf("even case A should map to current, got %+v", res.Cases[0])
		}
		if res.Cases[1].Winner != "baseline" {
			t.Fatalf("odd case A should map to baseline, got %+v", res.Cases[1])
		}
		// Judge payloads: even A=cur0/B=base0; odd A=base1/B=cur1.
		judge0 := server.Requests[2]
		judge1 := server.Requests[5]
		if !strings.Contains(judge0.Messages[1].Content, `"output_a":"cur0"`) || !strings.Contains(judge0.Messages[1].Content, `"output_b":"base0"`) {
			t.Fatalf("even judge payload wrong: %s", judge0.Messages[1].Content)
		}
		if !strings.Contains(judge1.Messages[1].Content, `"output_a":"base1"`) || !strings.Contains(judge1.Messages[1].Content, `"output_b":"cur1"`) {
			t.Fatalf("odd judge payload wrong: %s", judge1.Messages[1].Content)
		}
		for i, call := range []int{2, 5} {
			req := server.Requests[call]
			combined := req.Messages[0].Content + "\n" + req.Messages[1].Content
			for _, forbidden := range []string{"cur-skill", "base-skill", cur, base, "current", "baseline"} {
				if strings.Contains(combined, forbidden) {
					t.Fatalf("judge request %d leaks %q: %s", i, forbidden, combined)
				}
			}
		}
		if res.Summary.CurrentWins != 1 || res.Summary.BaselineWins != 1 || res.Summary.Ties != 0 || res.Summary.ErrorCases != 0 {
			t.Fatalf("unexpected summary: %+v", res.Summary)
		}
	})

	t.Run("expected_output included in judge payload when present", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":              "expected",
			"prompt":          "p",
			"expected_output": "EXPECTED_TEXT",
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, chatEnvelope("out")
			default:
				return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "e"))
			}
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		if res.Cases[0].Error != "" || res.Cases[0].Winner != "tie" {
			t.Fatalf("unexpected result: %+v", res.Cases[0])
		}
		if !strings.Contains(server.Requests[2].Messages[1].Content, `"expected_output":"EXPECTED_TEXT"`) {
			t.Fatalf("judge payload missing expected_output: %s", server.Requests[2].Messages[1].Content)
		}
	})

	t.Run("judge response validation errors", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":     "judge-bad",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		badResponses := map[string]string{
			"invalid json":      "not json",
			"markdown fenced":   "```json\n{\"winner\":\"A\",\"reason\":\"r\",\"evidence\":\"e\"}\n```",
			"missing winner":    `{"reason":"r","evidence":"e"}`,
			"invalid winner":    `{"winner":"current","reason":"r","evidence":"e"}`,
			"empty reason":      `{"winner":"A","reason":" ","evidence":"e"}`,
			"empty evidence":    `{"winner":"A","reason":"r","evidence":""}`,
			"non-string winner": `{"winner":1,"reason":"r","evidence":"e"}`,
		}
		for name, judgeResp := range badResponses {
			t.Run(name, func(t *testing.T) {
				server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
					switch call {
					case 1, 2:
						return http.StatusOK, chatEnvelope("ok")
					default:
						return http.StatusOK, chatEnvelope(judgeResp)
					}
				})
				res := skill.Compare(cur2, base2, compareOpts(server.URL))
				c := res.Cases[0]
				if c.Error == "" || c.Winner != "" || c.Reason != "" || c.Evidence != "" {
					t.Fatalf("expected judge schema error, got %+v", c)
				}
				if !c.Current.Passed || !c.Baseline.Passed {
					t.Fatalf("side results should be preserved on judge error: %+v", c)
				}
				if res.Summary.ErrorCases != 1 {
					t.Fatalf("expected error case count: %+v", res.Summary)
				}
			})
		}
	})

	t.Run("judge model fallback and provider error", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":     "judge-model",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, chatEnvelope("ok")
			default:
				return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "e"))
			}
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		if res.Cases[0].Error != "" || server.Requests[0].Model != "test-model" || server.Requests[2].Model != "test-model" {
			t.Fatalf("unexpected fallback models: %+v", server.Requests)
		}
		opts := compareOpts(server.URL)
		opts.JudgeModel = "judge-model"
		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, chatEnvelope("ok")
			default:
				return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "e"))
			}
		})
		opts.BaseURL = server2.URL
		_ = skill.Compare(cur2, base2, opts)
		if server2.Requests[0].Model != "test-model" || server2.Requests[2].Model != "judge-model" {
			t.Fatalf("unexpected judge override models: %+v", server2.Requests)
		}
	})

	t.Run("provider error on judge sets case error", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":     "judge-err",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call <= 2 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusInternalServerError, "boom"
		})
		res := skill.Compare(cur2, base2, compareOpts(server.URL))
		c := res.Cases[0]
		if c.Error == "" || c.Winner != "" || res.Summary.ErrorCases != 1 {
			t.Fatalf("expected judge provider error: %+v", res)
		}
	})

	t.Run("no cache on repeat invocation", func(t *testing.T) {
		cur2 := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base2 := compareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCompareManifest(t, cur2, evalManifestJSON(map[string]any{
			"id":     "no-cache",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call%3 == 0 {
				return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "e"))
			}
			return http.StatusOK, chatEnvelope("ok")
		})
		for i := 0; i < 2; i++ {
			res := skill.Compare(cur2, base2, compareOpts(server.URL))
			if res.Error != "" || res.Cases[0].Error != "" {
				t.Fatalf("unexpected compare result: %+v", res)
			}
		}
		if server.Calls != 6 {
			t.Fatalf("compare must not cache; expected 6 calls, got %d", server.Calls)
		}
	})
}

func TestLC3_Compare_CustomizationByModel(t *testing.T) {
	cur := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
	base := compareSkill(t, "base-skill", "BASELINE_BODY\n")
	writeCompareManifest(t, cur, evalManifestJSON(map[string]any{
		"id":              "case",
		"prompt":          "Say ok",
		"expected_output": "ok",
		"assertions": []map[string]any{
			{"type": "contains", "value": "ok"},
		},
	}))
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		if call <= 2 {
			return http.StatusOK, chatEnvelope("ok")
		}
		return http.StatusOK, chatEnvelope(compareJudgeContent("tie", "same", "both ok"))
	})
	opts := compareOpts(server.URL)
	opts.JudgeModel = "judge-model"
	opts.Customization = skill.LLMRequestCustomization{
		Headers: map[string]string{"X-Global": "global"},
		Request: map[string]any{"provider": map[string]any{"sort": "price"}},
		Models: map[string]skill.LLMModelRequestCustomization{
			"test-model": {
				Headers: map[string]string{"X-Model": "exec"},
				Request: map[string]any{
					"provider": map[string]any{"sort": "throughput", "zdr": true},
					"plugins":  []any{map[string]any{"id": "exec"}},
				},
			},
			"judge-model": {
				Headers: map[string]string{"X-Judge": "yes"},
				Request: map[string]any{
					"provider": map[string]any{"sort": "quality"},
					"plugins":  []any{map[string]any{"id": "judge"}},
				},
			},
		},
	}
	res := skill.Compare(cur, base, opts)
	if res.Error != "" || res.Cases[0].Error != "" || server.Calls != 3 {
		t.Fatalf("unexpected compare result: %+v calls=%d", res, server.Calls)
	}
	for _, call := range []int{0, 1, 2} {
		if server.Headers[call].Get("X-Global") != "global" {
			t.Fatalf("call %d missing global header: %q", call+1, server.Headers[call].Get("X-Global"))
		}
	}
	if server.Headers[0].Get("X-Model") != "exec" || server.Headers[1].Get("X-Model") != "exec" || server.Headers[2].Get("X-Judge") != "yes" {
		t.Fatalf("unexpected model headers: %#v", server.Headers)
	}
	for _, call := range []int{0, 1} {
		provider := server.Raw[call]["provider"].(map[string]any)
		if provider["sort"] != "throughput" || provider["zdr"] != true {
			t.Fatalf("side %d provider not merged: %#v", call+1, provider)
		}
		plugins := server.Raw[call]["plugins"].([]any)
		if len(plugins) != 1 || plugins[0].(map[string]any)["id"] != "exec" {
			t.Fatalf("side %d plugins not replaced: %#v", call+1, plugins)
		}
	}
	judgeProvider := server.Raw[2]["provider"].(map[string]any)
	if judgeProvider["sort"] != "quality" || judgeProvider["zdr"] != nil {
		t.Fatalf("judge override leaked or failed to merge: %#v", judgeProvider)
	}
	judgePlugins := server.Raw[2]["plugins"].([]any)
	if len(judgePlugins) != 1 || judgePlugins[0].(map[string]any)["id"] != "judge" {
		t.Fatalf("unexpected judge plugins: %#v", judgePlugins)
	}
}

func TestLC4_Compare_InvalidCustomizationAborts(t *testing.T) {
	cur := compareSkill(t, "cur-skill", "CURRENT_BODY\n")
	base := compareSkill(t, "base-skill", "BASELINE_BODY\n")
	writeCompareManifest(t, cur, evalManifestJSON(map[string]any{
		"id":         "case",
		"prompt":     "Say ok",
		"assertions": []map[string]any{{"type": "contains", "value": "ok"}},
	}))
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		return http.StatusOK, chatEnvelope("ok")
	})
	opts := compareOpts(server.URL)
	opts.Customization = skill.LLMRequestCustomization{Headers: map[string]string{"Content-Type": "text/plain"}}
	res := skill.Compare(cur, base, opts)
	if !strings.Contains(res.Error, `global header "Content-Type" is reserved`) {
		t.Fatalf("unexpected error: %q", res.Error)
	}
	if server.Calls != 0 {
		t.Fatalf("expected no provider calls, got %d", server.Calls)
	}
}
