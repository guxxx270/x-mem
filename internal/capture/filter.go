package capture

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"x-mem/internal/textutil"
)

// Signal words: a sentence with one of these may be worth keeping.
var cnSignals = []string{
	"决定", "定了", "定下", "以后", "今后", "从今天起", "从现在起", "往后", "改成", "改为", "改到", "换成",
	"一律", "统一", "必须", "不要", "不许", "不准", "禁止", "别再", "不再", "记住", "记一下", "记下来",
	"约定", "规定", "原因是", "踩坑", "教训", "下次", "务必", "千万", "默认用", "优先用",
	"偏好", "习惯", "喜欢用", "不喜欢", "我们用", "统一用",
}

// English signal words, as in agentcairn.
var enSignals = []string{
	"decided", "decision", "always", "never", "instead", "from now on", "going forward", "remember",
	"don't", "do not", "must", "prefer", "convention", "the reason is", "lesson", "gotcha", "switch to",
}

// Short replies that are never memory.
var acks = map[string]bool{
	"好": true, "好的": true, "好滴": true, "好嘞": true, "嗯": true, "嗯嗯": true, "继续": true, "可以": true,
	"行": true, "对": true, "对的": true, "是的": true, "是": true, "没问题": true, "谢谢": true, "收到": true,
	"ok": true, "okay": true, "yes": true, "no": true, "thanks": true, "go": true, "go on": true,
	"continue": true, "sure": true, "lgtm": true, "继续吧": true, "开始吧": true, "好的继续": true,
}

var (
	privateRe  = regexp.MustCompile(`(?s)<private>.*?</private>`)
	sentenceRe = regexp.MustCompile(`[^。！？!?\n；;]+[。！？!?；;]?`)
	fenceRe    = regexp.MustCompile("```")
)

// A correction is you telling the assistant that what it just did or said
// was wrong. It rarely carries a signal word and is often short, so it is
// recognised by how the message opens.
var (
	// A word of hesitation before the correction itself.
	fillerRe = regexp.MustCompile(`(?i)^(?:[呃额嗯哎诶唉啊哦]+|等等|等一下|等下|停|stop|wait|h+m+|u[hm]+)(?:[，,。.！!…~～\s]+|$)`)

	cnCorrectionLead = regexp.MustCompile(`^(?:` +
		`(?:这样|这个|这)?不对` +
		`|不是[，,。.！!：:、\s]|不是(?:这样|这个|这里|这么|让你|叫你|说|要)|我不是(?:让你|叫你|说|要)` +
		`|(?:你|又)?(?:搞|弄|理解|写|改|放|用|看)错|你?错了` +
		`|你又|你怎么(?:又|还|把|没|不|就|直接)|怎么又|又(?:忘|来了|是这样|把|在|没)` +
		`|你为什么(?:要|不|没)|谁让你|我?没让你|我?没叫你` +
		`|我说的是|我是说|我的意思是|我要的是|我想要的是` +
		`|不应该|不该|应该(?:先|用|放|在|把)` +
		`|(?:都|早就|已经|之前|刚)?说(?:了|过)(?:(?:多少|几|好几)?(?:次|遍)|不|别|要|用|先)` +
		`|(?:搞|弄)反了|跑偏了)`)

	// What follows makes it another word: 不对称, 用错误码.
	notCorrection = map[string]string{"不对": "称等应齐外", "错": "误"}

	enCorrectionLead = regexp.MustCompile(`(?i)^(?:no[,.!]\s|nope\b|wrong\b|that(?:'s|’s| is) (?:wrong|not)\b|not what i\b|i (?:said|meant)\b|` +
		`you forgot\b|why did you\b|you (?:shouldn't|shouldn’t|should not|should have)\b|actually[, ]+no\b)`)

	// Said anywhere in a message, these are a correction too.
	cnCorrectionAny = []string{"我说的是", "我的意思是", "又忘了", "不是让你", "没让你", "谁让你", "你搞错", "你弄错",
		"你理解错", "理解错了", "搞反了", "弄反了", "说了多少", "说过多少"}
)

// correctionMax is how much of a correcting message is kept, in characters.
const correctionMax = 300

// OptOut in a message keeps the whole session out of memory.
const OptOut = "#不记"

// Candidate is something the user said that may be worth keeping: one
// sentence, or the opening of a message that corrects the assistant.
type Candidate struct {
	Sentence   string
	Message    string // the whole message it came from
	Context    string // the assistant's reply just before
	Session    string
	Cwd        string
	Time       string
	Correction bool // the user is correcting what Context says
}

// pasted is a message that is mostly something the user pasted: code, a
// log, a long document.
func pasted(msg string) bool {
	if fenceRe.MatchString(msg) || utf8.RuneCountInString(msg) > 1200 {
		return true
	}
	lines := strings.Split(msg, "\n")
	if len(lines) > 15 {
		return true
	}
	code := 0
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "at ") || strings.HasPrefix(t, "File \"") || strings.HasPrefix(t, "$ ") ||
			strings.HasSuffix(t, "{") || strings.HasSuffix(t, ";") || strings.HasPrefix(t, "Traceback") {
			code++
		}
	}
	return code >= 3
}

// Candidates picks the sentences of one user message worth a closer look.
// Length is counted in characters, not spaces: agentcairn counted words by
// spaces, so a whole Chinese sentence was one "word" and got dropped.
func Candidates(msg string) []string {
	msg = privateRe.ReplaceAllString(msg, " ")
	if pasted(msg) || strings.Contains(msg, OptOut) {
		return nil
	}
	whole := strings.ToLower(strings.TrimSpace(strings.Trim(msg, "。！!.~～ ")))
	if acks[whole] {
		return nil
	}
	var out []string
	for _, s := range sentenceRe.FindAllString(msg, -1) {
		s = strings.TrimSpace(s)
		if !longEnough(s) || acks[strings.ToLower(strings.Trim(s, "。！!.~～，, "))] {
			continue
		}
		if hasSignal(s) {
			out = append(out, s)
		}
	}
	return out
}

// Correction returns the opening of a message in which the user corrects the
// assistant, in the user's own words, or "" when the message is not one. It
// only looks at the message: whether there was a reply to correct is for the
// caller to know.
func Correction(msg string) string {
	msg = strings.TrimSpace(privateRe.ReplaceAllString(msg, " "))
	if msg == "" || pasted(msg) || strings.Contains(msg, OptOut) {
		return ""
	}
	head := fillerRe.ReplaceAllString(msg, "")
	lead := cnCorrectionLead.FindString(head)
	for end, next := range notCorrection {
		if r, _ := utf8.DecodeRuneInString(head[len(lead):]); strings.HasSuffix(lead, end) && strings.ContainsRune(next, r) {
			lead = ""
		}
	}
	if lead == "" {
		lead = enCorrectionLead.FindString(head)
	}
	// "不对" on its own says nothing to learn from: something has to follow.
	found := lead != "" && substance(head[len(lead):]) >= 2
	if !found && longEnough(msg) {
		for _, w := range cnCorrectionAny {
			if strings.Contains(msg, w) {
				found = true
				break
			}
		}
	}
	if !found {
		return ""
	}
	return firstSentences(msg, correctionMax)
}

// substance counts what carries meaning in s: Chinese characters and words.
func substance(s string) int {
	words := strings.FieldsFunc(s, func(r rune) bool {
		return textutil.IsCJK(r) || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return textutil.CJKLen(s) + len(words)
}

// firstSentences is the start of msg, whole sentences up to max characters
// (and always the first one, cut at max if it is longer).
func firstSentences(msg string, max int) string {
	end := 0
	for _, loc := range sentenceRe.FindAllStringIndex(msg, -1) {
		if end > 0 && utf8.RuneCountInString(msg[:loc[1]]) > max {
			break
		}
		end = loc[1]
	}
	out := strings.TrimSpace(msg[:end])
	if rs := []rune(out); len(rs) > max {
		out = string(rs[:max])
	}
	return out
}

func longEnough(s string) bool {
	cjk := textutil.CJKLen(s)
	if cjk >= 6 {
		return true
	}
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return cjk == 0 && len(words) >= 5 || cjk > 0 && cjk+len(words) >= 7
}

func hasSignal(s string) bool {
	for _, w := range cnSignals {
		if strings.Contains(s, w) {
			return true
		}
	}
	low := " " + strings.ToLower(s) + " "
	for _, w := range enSignals {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// guessKind is used when no host model is there to classify a sentence.
func guessKind(s string) string {
	for _, w := range []string{"以后", "今后", "一律", "统一", "必须", "不要", "不许", "不准", "禁止", "别再", "务必", "always", "never", "must", "don't", "do not"} {
		if strings.Contains(strings.ToLower(s), w) {
			return "rule"
		}
	}
	for _, w := range []string{"偏好", "习惯", "喜欢", "prefer"} {
		if strings.Contains(strings.ToLower(s), w) {
			return "preference"
		}
	}
	for _, w := range []string{"踩坑", "教训", "lesson", "gotcha"} {
		if strings.Contains(strings.ToLower(s), w) {
			return "lesson"
		}
	}
	return "decision"
}
