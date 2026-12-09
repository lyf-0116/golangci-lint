package processors

import (
	"encoding/json"
	"fmt"
	"go/token"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/golangci/golangci-lint/v2/pkg/config"
	"github.com/golangci/golangci-lint/v2/pkg/logutils"
	"github.com/golangci/golangci-lint/v2/pkg/result"
)

func deterministicIssues(count int) []*result.Issue {
	linters := []string{"aaa-rule", "bbb-rule", "new-rule", "old-rule", "zzz-rule"}
	severities := []string{"", "low", "medium", "high", "warning", "error"}

	issues := make([]*result.Issue, 0, count)
	for i := range count {
		column := 0
		if i%3 != 0 {
			column = i%80 + 1
		}

		issues = append(issues, &result.Issue{
			FromLinter: linters[i%len(linters)],
			Text:       fmt.Sprintf("deterministic issue %04d", i),
			Severity:   severities[i%len(severities)],
			Pos: token.Position{
				Filename: fmt.Sprintf("pkg/example/file_%02d.go", i%25),
				Line:     i%500 + 1,
				Column:   column,
				Offset:   i * 7,
			},
		})
	}

	return issues
}

func shuffleDeterministicIssues(t *testing.T, issues []*result.Issue, seed int64) []*result.Issue {
	t.Helper()

	shuffled := slices.Clone(issues)

	state := uint64(seed)*0x9e3779b97f4a7c15 + 1 //nolint:gosec // test seeds are small positive constants
	for i := len(shuffled) - 1; i > 0; i-- {
		state = state*6364136223846793005 + 1442695040888963407
		j := int((state >> 33) % uint64(i+1)) //nolint:gosec // bounded shuffle index on the test target
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	}

	return shuffled
}

func marshalDeterministicIssues(t *testing.T, issues []*result.Issue) []byte {
	t.Helper()

	data, err := json.Marshal(issues)
	require.NoError(t, err)

	return data
}

func runDeterministicSort(t *testing.T, issues []*result.Issue, order []string) []*result.Issue {
	t.Helper()

	cfg := &config.Output{SortOrder: slices.Clone(order)}
	processor := NewSortResults(cfg)

	got, err := processor.Process(issues)
	require.NoError(t, err)

	return got
}

func TestSortResults_DeterministicAcrossArrivalOrders(t *testing.T) {
	orders := [][]string{
		nil,
		{"file"},
		{"linter"},
		{"severity"},
		{"linter", "file"},
		{"severity", "file"},
		{"file", "severity"},
		{"linter", "severity", "file"},
	}

	for _, order := range orders {
		name := "default"
		if len(order) != 0 {
			name = strings.Join(order, "-")
		}

		t.Run(name, func(t *testing.T) {
			base := deterministicIssues(2000)
			want := marshalDeterministicIssues(t, runDeterministicSort(t, slices.Clone(base), order))

			for seed := int64(1); seed <= 12; seed++ {
				issues := shuffleDeterministicIssues(t, base, seed)
				got := runDeterministicSort(t, issues, order)

				require.Len(t, got, 2000)
				assert.Equal(t, want, marshalDeterministicIssues(t, got))
			}
		})
	}
}

func TestSortResults_TwoThousandIssuesWithinTwoSeconds(t *testing.T) {
	issues := deterministicIssues(2000)

	start := time.Now()
	got := runDeterministicSort(t, issues, []string{"linter", "file"})
	elapsed := time.Since(start)

	require.Len(t, got, 2000)
	assert.Less(t, elapsed, 2*time.Second, "sorting 2000 issues took %s", elapsed)
}

func TestSortResults_ZeroLineIssuesStableAtFileStart(t *testing.T) {
	issues := []*result.Issue{
		{
			FromLinter: "zzz-package-rule",
			Text:       "package-level warning",
			Pos:        token.Position{Filename: "pkg/file.go"},
		},
		{
			FromLinter: "aaa-line-rule",
			Text:       "later line",
			Pos:        token.Position{Filename: "pkg/file.go", Line: 42, Column: 3},
		},
		{
			FromLinter: "mmm-file-rule",
			Text:       "file-level warning",
			Pos:        token.Position{Filename: "pkg/file.go"},
		},
		{
			FromLinter: "bbb-line-rule",
			Text:       "earlier line",
			Pos:        token.Position{Filename: "pkg/file.go", Line: 7, Column: 1},
		},
	}

	want := marshalDeterministicIssues(t, runDeterministicSort(t, slices.Clone(issues), []string{"file"}))

	for seed := int64(1); seed <= 20; seed++ {
		got := runDeterministicSort(t, shuffleDeterministicIssues(t, issues, seed), []string{"file"})
		require.Equal(t, want, marshalDeterministicIssues(t, got))
		require.Zero(t, got[0].Line())
		require.Zero(t, got[1].Line())
		require.Equal(t, 7, got[2].Line())
		require.Equal(t, 42, got[3].Line())
	}
}

func TestUniqByLine_AlwaysKeepsMoreSpecificIssue(t *testing.T) {
	cases := []struct {
		name      string
		preferred *result.Issue
		other     *result.Issue
	}{
		{
			name: "precise new rule against line-only old rule",
			preferred: &result.Issue{
				FromLinter: "zzz-new-rule",
				Text:       "new precise diagnostic",
				Pos:        token.Position{Filename: "pkg/file.go", Line: 42, Column: 9},
			},
			other: &result.Issue{
				FromLinter: "aaa-old-rule",
				Text:       "old line diagnostic",
				Pos:        token.Position{Filename: "pkg/file.go", Line: 42},
			},
		},
		{
			name: "precise old rule against line-only new rule",
			preferred: &result.Issue{
				FromLinter: "aaa-old-rule",
				Text:       "old precise diagnostic",
				Pos:        token.Position{Filename: "pkg/file.go", Line: 42, Column: 9},
			},
			other: &result.Issue{
				FromLinter: "zzz-new-rule",
				Text:       "new line diagnostic",
				Pos:        token.Position{Filename: "pkg/file.go", Line: 42},
			},
		},
		{
			name: "column position wins for zero line group",
			preferred: &result.Issue{
				FromLinter: "zzz-package-new",
				Text:       "package precise",
				Pos:        token.Position{Filename: "pkg/package.go", Column: 4},
			},
			other: &result.Issue{
				FromLinter: "aaa-package-old",
				Text:       "package broad",
				Pos:        token.Position{Filename: "pkg/package.go"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for seed := int64(1); seed <= 24; seed++ {
				processor := NewUniqByLine(true)
				issues := shuffleDeterministicIssues(t, []*result.Issue{tc.preferred, tc.other}, seed)

				got, err := processor.Process(issues)
				require.NoError(t, err)
				require.Len(t, got, 1)
				assert.Same(t, tc.preferred, got[0])
			}
		})
	}
}

func TestUniqByLine_DeterministicWinnersForThousandLines(t *testing.T) {
	base := make([]*result.Issue, 0, 2000)
	for line := 1; line <= 1000; line++ {
		file := fmt.Sprintf("pkg/line_%03d.go", line%50)
		preferred := &result.Issue{
			FromLinter: fmt.Sprintf("new-rule-%03d", line%7),
			Text:       fmt.Sprintf("precise-%04d", line),
			Pos:        token.Position{Filename: file, Line: line, Column: line%70 + 1},
		}
		other := &result.Issue{
			FromLinter: fmt.Sprintf("old-rule-%03d", line%11),
			Text:       fmt.Sprintf("broad-%04d", line),
			Pos:        token.Position{Filename: file, Line: line},
		}

		base = append(base, preferred, other)
	}

	processor := NewUniqByLine(true)
	want, err := processor.Process(slices.Clone(base))
	require.NoError(t, err)
	require.Len(t, want, 1000)
	wantJSON := marshalDeterministicIssues(t, want)

	for seed := int64(1); seed <= 16; seed++ {
		processor := NewUniqByLine(true)
		got, err := processor.Process(shuffleDeterministicIssues(t, base, seed))
		require.NoError(t, err)
		require.Len(t, got, 1000)
		assert.JSONEq(t, string(wantJSON), string(marshalDeterministicIssues(t, got)))

		for _, issue := range got {
			assert.True(t, strings.HasPrefix(issue.Text, "precise-"))
			assert.NotZero(t, issue.Column())
		}
	}
}

func TestStableIssueLimitsDoNotChangeConfiguredCaps(t *testing.T) {
	logger := logutils.NewStderrLog(logutils.DebugKeyEmpty)

	t.Run("max same issues", func(t *testing.T) {
		base := make([]*result.Issue, 20)
		for i := range base {
			base[i] = &result.Issue{
				FromLinter: "same-linter",
				Text:       "same text",
				Pos:        token.Position{Filename: "pkg/same.go", Line: i + 1, Column: i + 1},
			}
		}

		for seed := int64(1); seed <= 12; seed++ {
			processor := NewMaxSameIssues(3, logger, &config.Config{})
			got, err := processor.Process(shuffleDeterministicIssues(t, base, seed))
			require.NoError(t, err)
			require.Len(t, got, 3)
			assert.Equal(t, []int{1, 2, 3}, []int{got[0].Line(), got[1].Line(), got[2].Line()})
		}

		processor := NewMaxSameIssues(0, logger, &config.Config{})
		got, err := processor.Process(slices.Clone(base))
		require.NoError(t, err)
		require.Len(t, got, 20)
	})

	t.Run("max issues per linter", func(t *testing.T) {
		base := make([]*result.Issue, 20)
		for i := range base {
			base[i] = &result.Issue{
				FromLinter: "same-linter",
				Text:       fmt.Sprintf("different text %02d", i),
				Pos:        token.Position{Filename: "pkg/linter.go", Line: i + 1, Column: i + 1},
			}
		}

		for seed := int64(1); seed <= 12; seed++ {
			processor := NewMaxFromLinter(2, logger, &config.Config{})
			got, err := processor.Process(shuffleDeterministicIssues(t, base, seed))
			require.NoError(t, err)
			require.Len(t, got, 2)
			assert.Equal(t, 1, got[0].Line())
			assert.Equal(t, 2, got[1].Line())
		}
	})
}

func TestReportProcessorChain_DeterministicFinalReport(t *testing.T) {
	logger := logutils.NewStderrLog(logutils.DebugKeyEmpty)

	base := deterministicIssues(2000)

	for i := range 24 {
		base = append(base, &result.Issue{
			FromLinter: "repeat-linter",
			Text:       "repeated text",
			Pos: token.Position{
				Filename: fmt.Sprintf("pkg/repeat_%d.go", i%3),
				Line:     i + 1,
				Column:   i + 1,
			},
		})
	}

	base = append(base,
		&result.Issue{
			FromLinter: "zzz-new-rule",
			Text:       "special precise same-line issue",
			Pos:        token.Position{Filename: "pkg/special.go", Line: 99, Column: 12},
		},
		&result.Issue{
			FromLinter: "aaa-old-rule",
			Text:       "special broad same-line issue",
			Pos:        token.Position{Filename: "pkg/special.go", Line: 99},
		},
		&result.Issue{
			FromLinter: "zzz-package-rule",
			Text:       "special precise package issue",
			Pos:        token.Position{Filename: "pkg/package.go", Column: 5},
		},
		&result.Issue{
			FromLinter: "aaa-package-rule",
			Text:       "special broad package issue",
			Pos:        token.Position{Filename: "pkg/package.go"},
		},
	)

	runChain := func(seed int64) []*result.Issue {
		t.Helper()

		issues := shuffleDeterministicIssues(t, base, seed)

		var err error
		issues, err = NewUniqByLine(true).Process(issues)
		require.NoError(t, err)

		issues, err = NewMaxPerFileFromLinter(&config.Config{}).Process(issues)
		require.NoError(t, err)

		issues, err = NewMaxSameIssues(5, logger, &config.Config{}).Process(issues)
		require.NoError(t, err)

		issues, err = NewMaxFromLinter(0, logger, &config.Config{}).Process(issues)
		require.NoError(t, err)

		issues, err = NewSortResults(&config.Output{SortOrder: []string{"linter", "file"}}).Process(issues)
		require.NoError(t, err)

		return issues
	}

	start := time.Now()
	want := marshalDeterministicIssues(t, runChain(1))
	chainDuration := time.Since(start)
	assert.Less(t, chainDuration, 2*time.Second)

	var finalIssues []*result.Issue
	for seed := int64(2); seed <= 10; seed++ {
		got := runChain(seed)
		assert.Equal(t, want, marshalDeterministicIssues(t, got))
		if seed == 10 {
			finalIssues = got
		}
	}

	keptTexts := make(map[string]int, len(finalIssues))
	for _, issue := range finalIssues {
		keptTexts[issue.Text]++
	}

	assert.Equal(t, 1, keptTexts["special precise same-line issue"])
	assert.Zero(t, keptTexts["special broad same-line issue"])
	assert.Equal(t, 1, keptTexts["special precise package issue"])
	assert.Zero(t, keptTexts["special broad package issue"])
	assert.Equal(t, 5, keptTexts["repeated text"])
}
