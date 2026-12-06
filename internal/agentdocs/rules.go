package agentdocs

import (
	"regexp"
	"strings"
)

// The rules below used to be prose ("no approval gates", "don't file review
// tasks", "don't promise an iteration count"). They're functions so that every
// package that builds agent-facing text (prompts in Go, persona files, docs)
// can test its own text against the same rules.

var ceremonyPatterns = []*regexp.Regexp{
	// "file a code review bead", "create a QA task", "open an approval ticket"
	regexp.MustCompile(`(?i)\b(file|create|open|add|raise|submit)\b[^.\n]{0,40}\b(code[- ]?review|review|qa|approval|sign-?off|verification)\b[^.\n]{0,20}\b(bead|task|ticket|issue|step|node|gate)s?\b`),
	// "wait for CEO approval", "waiting on review"
	regexp.MustCompile(`(?i)\bwait(s|ing)?\s+(for|on|until)\b[^.\n]{0,40}\b(approv\w*|sign-?off|review\w*|go-ahead|permission)\b`),
	// "request approval", "get sign-off from"
	regexp.MustCompile(`(?i)\b(request|ask for|seek|get|obtain|needs?)\b[^.\n]{0,30}\b(approval|sign-?off)\b`),
	// "hand it off to QA", "hand off to the reviewer"
	regexp.MustCompile(`(?i)\bhand(s|ing)?\s+(it\s+|the\s+\w+\s+|this\s+\w*\s*)?off\s+to\b`),
	// "approval gate", "review step", "QA stage"
	regexp.MustCompile(`(?i)\b(approval|review|qa|sign-?off)\s+(gate|step|stage|phase|checkpoint)s?\b`),
}

var negation = regexp.MustCompile(`(?i)\b(don'?t|do not|doesn'?t|does not|never|no|not|nobody|without|instead of|isn'?t|won'?t|nor)\b`)

// A markdown heading like "What you don't do" or "What frustrates me" turns
// every line under it into a counter-example.
var negatingHeading = regexp.MustCompile(`(?i)\b(don'?t|do not|never|not|avoid|anti-?patterns?|frustrat\w*|mistakes?)\b`)

// CeremonyViolations returns the sentences in text that tell an agent to add
// ceremony around its own work: file review or QA tasks, wait for approval,
// hand work to someone else, or pass through a gate. Whoever picks up a task
// owns it to done. A sentence that negates the instruction ("don't file a
// review task") is fine, and so is anything under a negating markdown heading.
func CeremonyViolations(text string) []string {
	var out []string
	negated := false
	for _, s := range sentences(text) {
		if h := strings.TrimSpace(s); strings.HasPrefix(h, "#") {
			negated = negatingHeading.MatchString(h)
			continue
		}
		if negated {
			continue
		}
		for _, re := range ceremonyPatterns {
			loc := re.FindStringIndex(s)
			if loc == nil {
				continue
			}
			if negation.MatchString(s[:loc[0]]) {
				continue
			}
			out = append(out, strings.TrimSpace(s))
			break
		}
	}
	return out
}

var iterationBudget = regexp.MustCompile(`(?i)\b(you have|you get|you've got|budget of|up to|limit of|max(imum)?( of)?)\s+(~\s*|about\s+|around\s+|roughly\s+|approximately\s+|at most\s+)?\d+\s+(tool\s+|loop\s+)?(iterations|turns|steps)\b`)

// HardcodedIterationBudget returns the first phrase in text that promises a
// specific iteration budget, or "". The budget belongs to whoever runs the
// loop, so shared text (prompts used by several loops, persona files) must
// not state one.
func HardcodedIterationBudget(text string) string {
	return iterationBudget.FindString(text)
}

var (
	sentenceEnd = regexp.MustCompile(`[.!?]\s+`)
	blockStart  = regexp.MustCompile(`^\s*(#|[-*+]\s|\d+[.)]\s|\||>|` + "```" + `)`)
)

// sentences joins wrapped lines back into paragraphs and list items, then
// splits them at sentence ends. Headings come out as their own sentences so
// callers can track sections. Good enough for lints: a wrong split only
// changes the window a pattern sees.
func sentences(text string) []string {
	var blocks []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			blocks = append(blocks, cur.String())
			cur.Reset()
		}
	}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			flush()
		case strings.HasPrefix(trimmed, "#"):
			flush()
			blocks = append(blocks, trimmed)
		case blockStart.MatchString(line):
			flush()
			cur.WriteString(trimmed)
		default:
			if cur.Len() > 0 {
				cur.WriteByte(' ')
			}
			cur.WriteString(trimmed)
		}
	}
	flush()
	var out []string
	for _, b := range blocks {
		if strings.HasPrefix(b, "#") {
			out = append(out, b)
			continue
		}
		out = append(out, sentenceEnd.Split(b, -1)...)
	}
	return out
}
