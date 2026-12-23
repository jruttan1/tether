// Package redact replaces secrets in transcript content before it is saved.
package redact

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Marker is the text that replaces a secret.
const Marker = "[REDACTED]"

const base64Chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

const (
	secretName = `((?:passw(?:or)?d|passphrase|[_-]pass|[_-]pwd|secret|credentials?|token|authorization` +
		`|(?:api|access|private|auth|signing|encryption|master)[_-]?key|(?-i:[A-Z0-9]_KEY))` +
		`(?:[_-]?key)?(?:[_-]?(?:[0-9]+|base|prod|production|staging|dev|test|live))?)`

	afterName = "\\\\*[\"'`]?\\]?(?::[ \\t]*string)?[ \\t]*(?::=|=>|={1,3}|:)[ \\t]*"

	quotedValue = `(?:\\*"((?:[^"\s\\]|\\.)+?)\\*"` +
		`|\\*'((?:[^'\s\\]|\\.)+?)\\*'` +
		"|\\\\*`((?:[^`\\s\\\\]|\\\\.)+?)\\\\*`)"

	plainValue = "([^\\s\"'`,;&<>)}\\]\\\\]+)"

	keyLinePrefix = `(?:\\+[nrt]|[\s"'+,>|→-]|[0-9]+[\t→])*`
	keyLine       = `(?:[A-Za-z0-9+/]{20,}={0,2}|(?:Proc-Type|DEK-Info|Version|Comment): [^\n\\"]*)`
	keyEnd        = `-----END [A-Z ]*PRIVATE KEY(?: BLOCK)?-----`
	keyShortLine  = `[A-Za-z0-9+/=]{1,20}`
)

var (
	privateKeyBegin = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----`)
	privateKeyEnd   = regexp.MustCompile(keyEnd)
	privateKeyLine  = regexp.MustCompile(`^` + keyLinePrefix + `(?:` + keyLine + `|` + keyShortLine + `|` + keyEnd + `)?\s*$`)
	privateKey      = regexp.MustCompile(`(` + privateKeyBegin.String() +
		`(?:` + keyLinePrefix + keyLine + `)+` +
		`(?:(?:` + keyLinePrefix + keyShortLine + `)?` + keyLinePrefix + keyEnd + `)?)`)

	knownFormat = regexp.MustCompile(`(?:\b|\\[nrt]|\[[0-9;]*m|%[0-9A-Fa-f]{2})(` + strings.Join([]string{
		`gh[oprsu]_[A-Za-z0-9_.-]{36,}`,
		`github_pat_\w{40,}`,
		`gl(?:pat|dt|rt|ptt|cbt|soat)-[\w.-]{20,}`,
		`(?:AKIA|ASIA|ABIA|ACCA)[A-Z2-7]{16}\b`,
		`AIza[\w-]{35}`,
		`GOCSPX-[\w-]{20,}`,
		`ya29\.[\w.-]{20,}`,
		`(?:xox[a-z]|xapp)-[\w.-]{10,}`,
		`(?:sk|rk)_(?:live|test)_\w{10,}`,
		`whsec_[A-Za-z0-9+/=]{20,}`,
		`SG\.[\w-]{16,}\.[\w-]{20,}`,
		`(?:npm|hf|gsk|ntn|sbp)_[A-Za-z0-9]{30,}`,
		`sb_secret_[\w-]{20,}`,
		`(?:vcp|vci|vca|vcr|vck)_\w{24,}`,
		`re_[A-Za-z0-9]{6,}_[A-Za-z0-9]{20,}`,
		`pypi-[\w-]{50,}`,
		`do[opr]_v1_[a-f0-9]{64}`,
		`lin_api_\w{30,}`,
		`shp(?:at|ca|pa|ss)_[a-fA-F0-9]{32}`,
		`xai-\w{40,}`,
		`pplx-\w{40,}`,
		`r8_\w{30,}`,
		`hvs\.[\w-]{24,}`,
		`AGE-SECRET-KEY-1[A-Z0-9]{58}`,
		`[0-9]{8,10}:AA[\w-]{33}`,
		`eyJ[\w-]{10,}\.eyJ[\w-]{10,}(?:\.[\w-]*)?`,
	}, `|`) + `)`)

	skKey      = regexp.MustCompile(`(?:\b|\\[nrt]|\[[0-9;]*m|%[0-9A-Fa-f]{2})(sk-[\w-]{20,})`)
	webhookURL = regexp.MustCompile(`(?:hooks\.slack\.com/(?:services|workflows|triggers)|discord(?:app)?\.com/api/webhooks)/([\w/-]{20,})`)
	urlUser    = regexp.MustCompile("[A-Za-z][A-Za-z0-9+.-]*://[^\\s/:@\"'`<>]*:([^\\s/\"'`<>\\\\]+)@")
	curlUser   = regexp.MustCompile(`\bcurl\b[^\n]*?[ \t](?:-u|--user)[ \t=]*\\*["']?[^\s:"']+:([^\s"'\\]+)`)
	authScheme = regexp.MustCompile(`(?i)authorization\\*["']?[ \t]*[:=][ \t]*\\*["']?(?:basic|bearer|token)[ \t]+([\w.~+/:=-]{8,})`)
	bearer     = regexp.MustCompile(`(?i)bearer[ \t]+([\w.~+/=-]{16,})`)
	cookie     = regexp.MustCompile(`(?i)\bcookie:[ \t]*([^\s=;]+=[^\r\n"'\\]+)`)

	envLine = regexp.MustCompile(`([A-Z0-9_]*(?:PASSWORD|PASSWD|PASSPHRASE|_PASS|_PWD|SECRET|TOKEN|API_?KEY|[A-Z0-9]_KEY|CREDENTIALS?)` +
		`(?:_KEY)?(?:_?(?:[0-9]+|BASE|PROD|PRODUCTION|STAGING|DEV|TEST|LIVE))?)=` +
		`(?:\\*"([^"\r\n\\]+)|\\*'([^'\r\n\\]+)|` + "([^\\s\"'`\\\\]+))")

	quotedAssignment = regexp.MustCompile(`(?i)` + secretName + afterName + quotedValue)
	plainAssignment  = regexp.MustCompile(`(?i)` + secretName + afterName + plainValue)
	quotedFlag       = regexp.MustCompile(`(?i)--[\w-]*?` + secretName + `[ \t]+` + quotedValue)
	plainFlag        = regexp.MustCompile(`(?i)--[\w-]*?` + secretName + `[ \t]+` + plainValue)

	unknownKey = regexp.MustCompile(`((?:\\[nrtbf]|h1:|base64,)?)([A-Za-z0-9_+/-]{24,}={0,2})`)
	knownID    = regexp.MustCompile(`^(?:[a-z]{2,12}_01[A-Za-z0-9]{20,}|call_[A-Za-z0-9]{20,}|sha[0-9]+-.*)$`)
	idField    = regexp.MustCompile(`(?:^id|_id|Id|ID|[uU]uid|UUID|signature|hash|integrity)$`)
	lowerHex   = regexp.MustCompile(`^[0-9a-f]*$`)

	secretField  = regexp.MustCompile(`(?i)` + secretName + `$`)
	headerField  = regexp.MustCompile(`(?i)^(?:(?:proxy-)?authorization|(?:set-)?cookie)$`)
	passwordName = regexp.MustCompile(`(?i)pass|pwd`)
	reference    = regexp.MustCompile(`^(?:\$\(.*|\$\{\w+\}|\$[A-Z_][A-Z0-9_]*|<[^>]*>?|true|false|null|none|undefined)$`)
)

type rule struct {
	hints    []string
	pattern  *regexp.Regexp
	isSecret func(name, value string) bool
}

var unknownKeyRule = rule{nil, unknownKey, isUnknownKey}

var nameHints = []string{"pass", "pwd", "secret", "credential", "token", "authorization", "key"}

var privateKeyRule = rule{nil, privateKey, always}

var lineRules = []rule{
	{nil, knownFormat, always},
	{[]string{"sk-"}, skKey, looksRandomValue},
	{[]string{"hooks.slack.com", "/api/webhooks"}, webhookURL, always},
	{[]string{"://"}, urlUser, notReference},
	{[]string{"curl"}, curlUser, notReference},
	{[]string{"authorization"}, authScheme, notReference},
	{[]string{"bearer"}, bearer, looksRandomValue},
	{[]string{"cookie:"}, cookie, always},
	{nameHints, envLine, isEnvSecret},
	{nameHints, quotedAssignment, isQuotedSecret},
	{nameHints, plainAssignment, isPlainSecret},
	{[]string{"--"}, quotedFlag, isQuotedSecret},
	{[]string{"--"}, plainFlag, isPlainSecret},
}

// Redactor replaces secrets, and its zero value knows only the built-in rules.
type Redactor struct {
	projectSecrets []string
}

// Text returns s with every secret it recognises replaced by Marker.
func (r Redactor) Text(s string) string {
	return r.redact("", s)
}

func (r Redactor) redact(field, s string) string {
	for _, secret := range r.projectSecrets {
		s = replaceWhole(s, secret)
	}
	if isBlob(s) {
		return s
	}
	s = privateKeyRule.apply(s)
	var out strings.Builder
	for line := range strings.Lines(s) {
		lower := strings.ToLower(line)
		for _, rule := range lineRules {
			if rule.mightMatch(lower) {
				line = rule.apply(line)
			}
		}
		if !idField.MatchString(field) {
			line = unknownKeyRule.apply(line)
		}
		out.WriteString(line)
	}
	return out.String()
}

// JSON redacts the strings in one JSON value, such as a transcript line, and treats invalid JSON as plain text.
func (r Redactor) JSON(raw []byte) []byte {
	if !json.Valid(raw) {
		return []byte(r.Text(string(raw)))
	}
	var out bytes.Buffer
	var name string
	var before byte
	insideKey := false
	for i := 0; i < len(raw); {
		if raw[i] != '"' {
			if !unicode.IsSpace(rune(raw[i])) {
				before = raw[i]
			}
			out.WriteByte(raw[i])
			i++
			continue
		}
		token := stringToken(raw[i:])
		i += len(token)
		var value string
		if json.Unmarshal(token, &value) != nil {
			out.Write(token)
			continue
		}
		field := ""
		if before == ':' {
			field = name
		}
		clean := r.redact(field, value)
		if field != "" && isSecretField(field, value) || insideKey && privateKeyLine.MatchString(value) {
			clean = Marker
		}
		insideKey = endsInsideKey(value, insideKey && clean == Marker)
		if clean == value {
			out.Write(token)
		} else {
			quoted, _ := json.Marshal(clean)
			out.Write(quoted)
		}
		name, before = value, '"'
	}
	return out.Bytes()
}

func isBlob(s string) bool {
	return len(s) > 1000 && strings.Trim(s, base64Chars) == ""
}

func (r rule) mightMatch(lower string) bool {
	return r.hints == nil || slices.ContainsFunc(r.hints, func(hint string) bool { return strings.Contains(lower, hint) })
}

func (r rule) apply(s string) string {
	var out strings.Builder
	copied := 0
	for _, groups := range r.pattern.FindAllStringSubmatchIndex(s, -1) {
		start, end := lastGroup(groups)
		if !r.isSecret(s[groups[2]:groups[3]], s[start:end]) {
			continue
		}
		out.WriteString(s[copied:start])
		out.WriteString(Marker)
		copied = end
	}
	if copied == 0 {
		return s
	}
	out.WriteString(s[copied:])
	return out.String()
}

func lastGroup(groups []int) (start, end int) {
	for i := len(groups) - 2; i > 0; i -= 2 {
		if groups[i] >= 0 {
			return groups[i], groups[i+1]
		}
	}
	return groups[0], groups[1]
}

func stringToken(raw []byte) []byte {
	end := 1
	for raw[end] != '"' {
		if raw[end] == '\\' {
			end++
		}
		end++
	}
	return raw[:end+1]
}

func endsInsideKey(s string, inside bool) bool {
	if begins := privateKeyBegin.FindAllStringIndex(s, -1); begins != nil {
		s, inside = s[begins[len(begins)-1][1]:], true
	}
	return inside && !privateKeyEnd.MatchString(s)
}

func isSecretField(name, value string) bool {
	if headerField.MatchString(name) {
		return len(value) >= 8 && notReference(name, value)
	}
	return secretField.MatchString(name) && !strings.ContainsAny(value, " \t\r\n") && isQuotedSecret(name, value)
}

func always(_, _ string) bool { return true }

func notReference(_, value string) bool {
	return value != Marker && !reference.MatchString(value)
}

func looksRandomValue(_, value string) bool { return looksRandom(value) }

func isEnvSecret(name, value string) bool {
	if strings.HasSuffix(name, "_KEY") && !looksRandom(value) {
		return false
	}
	return len(value) >= 4 && notReference(name, value)
}

func isQuotedSecret(name, value string) bool {
	if passwordName.MatchString(name) {
		return len(value) >= 4 && notReference(name, value)
	}
	return looksRandom(value) && notReference(name, value)
}

func isPlainSecret(name, value string) bool {
	if strings.ContainsAny(value, "([{") || !strings.ContainsFunc(value, unicode.IsDigit) || !notReference(name, value) {
		return false
	}
	return looksRandom(value) || passwordName.MatchString(name) && len(value) >= 6
}

func isUnknownKey(prefix, value string) bool {
	return prefix != "h1:" && prefix != "base64," && !knownID.MatchString(value) && looksScrambled(value)
}

func looksScrambled(s string) bool {
	switches, letters := 0, 0
	for part := range strings.FieldsFuncSeq(s, func(c rune) bool { return strings.ContainsRune("_+/=-", c) }) {
		if lowerHex.MatchString(part) {
			continue
		}
		letters += len(part)
		for i := 1; i < len(part); i++ {
			last, next := charKind(part[i-1]), charKind(part[i])
			if last != next && !(last == upper && next == lower) {
				switches++
			}
		}
	}
	return letters >= 20 && switches*100 >= letters*25
}

type kind int

const (
	digit kind = iota
	lower
	upper
)

func charKind(c byte) kind {
	switch {
	case c >= '0' && c <= '9':
		return digit
	case c >= 'a' && c <= 'z':
		return lower
	default:
		return upper
	}
}

func looksRandom(s string) bool {
	hasDigit := strings.ContainsFunc(s, unicode.IsDigit)
	hasLower := strings.ContainsFunc(s, unicode.IsLower)
	hasUpper := strings.ContainsFunc(s, unicode.IsUpper)
	return s != Marker && (len(s) >= 8 && hasDigit && (hasLower || hasUpper) || len(s) >= 20 && hasLower && hasUpper)
}
