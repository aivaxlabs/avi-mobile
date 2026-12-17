package avi

import (
	"encoding/json"
	"strings"
	"testing"
)

func testVisuals(t *testing.T, source string) []visualBlock {
	t.Helper()
	var blocks []visualBlock
	if err := json.Unmarshal([]byte(Visualize(source)), &blocks); err != nil {
		t.Fatal(err)
	}
	return blocks
}

func TestVisualCharts(t *testing.T) {
	for _, style := range []string{"pie", "bar", "line", "progress"} {
		source := `::avi-chart{type="` + style + `" data='[{"label":"GET","value":2,"max":8},{"label":"POST","value":6,"max":12}]'}`
		blocks := testVisuals(t, source)
		if len(blocks) != 1 || len(blocks[0].Points) != 2 || blocks[0].Style != style {
			t.Fatalf("invalid %s: %+v", style, blocks)
		}
		want := map[string]float64{"pie": 0.75, "bar": 1, "line": 1, "progress": 0.5}
		if blocks[0].Points[1].Fraction != want[style] {
			t.Errorf("wrong fraction: %+v", blocks[0])
		}
	}
}

func TestVisualFallback(t *testing.T) {
	for _, source := range []string{
		`::avi-chart{type=pie data='[{"label":"A","value":1},{"label":"A","value":2}]'}`,
		`::avi-chart{type=bar data='[{"label":"A","value":-1}]'}`,
		`::avi-chart{type=progress data='[{"label":"A","value":3,"max":2}]'}`,
		`::avi-chart{type=line data='[{"label":"A","value":1e999}]'}`,
		`::avi-chart{type=line data='[{"label":"A","value":1,"script":"()"}]'}`,
		`::finding[bad]{level=P4}`,
		`:fileref{path="https://example.invalid"}`,
		`:fileref{path="main.go" line-from=10 line-to=9}`,
		":::avi-diff\n```diff\n+code\n```\nother\n:::",
		":::avi-tabs\n::secret[literal]\n:::",
		"```md\n::callout[sample]{kind=warning}\n```",
		"~~~\n::secret[literal]\n~~~",
		"    ::secret[literal]",
		":::avi-copy\n::secret[literal]",
		"inside `:secret[literal]` span",
	} {
		blocks := testVisuals(t, source)
		if len(blocks) != 1 || blocks[0].Kind != "markdown" || blocks[0].Text != source {
			t.Errorf("expected literal %q, got %+v", source, blocks)
		}
	}
}

func TestVisualNesting(t *testing.T) {
	source := "::::avi-tabs[Install]\n:::avi-tab[iOS]\n::callout[Done]{kind=success}\n:::\n:::avi-tab[Android]\n::latex[x^2]\n:::\n::::"
	blocks := testVisuals(t, source)
	if len(blocks) != 1 || len(blocks[0].Children) != 2 {
		t.Fatalf("missing tabs: %+v", blocks)
	}
	tabs := blocks[0].Children
	if tabs[0].Children[0].Style != "success" || tabs[1].Children[0].Text != "$$\nx^2\n$$" {
		t.Errorf("invalid nested content %+v", tabs)
	}
}

func TestVisualMixedContent(t *testing.T) {
	source := "See :fileref{path=main.go line-from=4}. :secret[test]\n:::avi-copy{label=Example}\n**bold**\n::secret[literal]\n:::\n:::mermaid-diagram\n```mermaid\ngraph LR\nA-->B\n```\n:::\n:::avi-diff\n```diff\n-old\n+new\n```\n:::"
	blocks := testVisuals(t, source)
	if len(blocks) != 5 || blocks[0].Text != "See `main.go:4`. " || blocks[1].Kind != "secret" || blocks[2].Text != "**bold**\n::secret[literal]" || !strings.HasPrefix(blocks[3].Text, "```mermaid") || blocks[4].Text != "-old\n+new" {
		t.Fatalf("wrong projection: %+v", blocks)
	}
}

func TestVisualInline(t *testing.T) {
	blocks := testVisuals(t, `:secret[one] and :secret[two]`)
	if len(blocks) != 3 || blocks[0].Text != "one" || blocks[1].Text != " and " || blocks[2].Text != "two" {
		t.Errorf("merged disclosures %+v", blocks)
	}
}

func TestVisualBudget(t *testing.T) {
	if Visualize(strings.Repeat("::secret[x]\n", 257)) != "[]" || Visualize(strings.Repeat("a", 512*1024+1)) != "[]" {
		t.Fatal("missing budget")
	}
}
