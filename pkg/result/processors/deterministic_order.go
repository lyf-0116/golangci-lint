package processors

import (
	"bytes"
	"cmp"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/golangci/golangci-lint/v2/pkg/result"
)

func sortIssuesCanonically(issues []*result.Issue) []*result.Issue {
	slices.SortFunc(issues, compareIssueIdentity)

	return issues
}

func sortIssuesByLinePreference(issues []*result.Issue) []*result.Issue {
	slices.SortFunc(issues, compareUniqByLineCandidate)

	return issues
}

func compareIssueIdentity(a, b *result.Issue) int {
	return cmp.Or(
		strings.Compare(a.FilePath(), b.FilePath()),
		cmp.Compare(a.Pos.Line, b.Pos.Line),
		cmp.Compare(a.Pos.Column, b.Pos.Column),
		cmp.Compare(a.Pos.Offset, b.Pos.Offset),
		strings.Compare(a.FromLinter, b.FromLinter),
		strings.Compare(a.Text, b.Text),
		strings.Compare(a.Severity, b.Severity),
		compareRanges(a.LineRange, b.LineRange),
		cmp.Compare(a.HunkPos, b.HunkPos),
		strings.Compare(a.RelativePath, b.RelativePath),
		strings.Compare(a.WorkingDirectoryRelativePath, b.WorkingDirectoryRelativePath),
		compareBools(a.ExpectNoLint, b.ExpectNoLint),
		strings.Compare(a.ExpectedNoLintLinter, b.ExpectedNoLintLinter),
		slices.Compare(a.SourceLines, b.SourceLines),
		compareSuggestedFixes(a.SuggestedFixes, b.SuggestedFixes),
	)
}

func compareUniqByLineCandidate(a, b *result.Issue) int {
	if comparison := compareUniqLineKey(a, b); comparison != equal {
		return comparison
	}

	if comparison := cmp.Compare(lineSpecificity(b), lineSpecificity(a)); comparison != equal {
		return comparison
	}

	return compareIssueIdentity(a, b)
}

func compareUniqLineKey(a, b *result.Issue) int {
	return cmp.Or(
		strings.Compare(a.FilePath(), b.FilePath()),
		cmp.Compare(a.Line(), b.Line()),
	)
}

func lineSpecificity(issue *result.Issue) int {
	switch {
	case issue.Pos.Column != 0:
		return 3
	case issue.LineRange != nil:
		return 2
	default:
		return 1
	}
}

func compareRanges(a, b *result.Range) int {
	if a == nil || b == nil {
		return compareBools(a != nil, b != nil)
	}

	return cmp.Or(
		cmp.Compare(a.From, b.From),
		cmp.Compare(a.To, b.To),
	)
}

func compareBools(a, b bool) int {
	if a == b {
		return equal
	}

	if !a {
		return less
	}

	return greater
}

func compareSuggestedFixes(a, b []analysis.SuggestedFix) int {
	if comparison := cmp.Compare(len(a), len(b)); comparison != equal {
		return comparison
	}

	for i := range a {
		if comparison := strings.Compare(a[i].Message, b[i].Message); comparison != equal {
			return comparison
		}

		if comparison := compareTextEdits(a[i].TextEdits, b[i].TextEdits); comparison != equal {
			return comparison
		}
	}

	return equal
}

func compareTextEdits(a, b []analysis.TextEdit) int {
	if comparison := cmp.Compare(len(a), len(b)); comparison != equal {
		return comparison
	}

	for i := range a {
		if comparison := cmp.Compare(a[i].Pos, b[i].Pos); comparison != equal {
			return comparison
		}

		if comparison := cmp.Compare(a[i].End, b[i].End); comparison != equal {
			return comparison
		}

		if comparison := bytes.Compare(a[i].NewText, b[i].NewText); comparison != equal {
			return comparison
		}
	}

	return equal
}
