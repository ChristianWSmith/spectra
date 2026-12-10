package macroopt

import "strings"

// TokKind classifies a SQL token for discovery. The tokenizer is a lexer,
// not a parser: it respects the lexical boundaries the spec requires
// (quoted identifiers, string literals, comments, macro invocations) and
// preserves byte offsets into the source so every fragment the optimizer
// proposes is an exact byte slice of the original text — reconstruction
// never re-serializes SQL.
type TokKind uint8

const (
	TokKeyword  TokKind = iota // bare word that is a SQL keyword
	TokIdent                   // bare word, quoted identifier
	TokNumber                  // numeric literal
	TokString                  // '...' string literal
	TokBind                    // :name, ?1, $name, @name placeholder
	TokOperator                // =, <>, ||, …
	TokPunct                   // ( ) , . ;
	TokMacro                   // {{…}} macro invocation, opaque
	TokComment                 // -- line / /* */ block: a barrier, never candidate content
)

// Token is one lexeme with its byte range in the tokenized string.
type Token struct {
	Kind  TokKind
	Start int
	End   int
}

// text returns the token's source text.
func (t Token) text(s string) string { return s[t.Start:t.End] }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isWordStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isWordChar(c byte) bool { return isWordStart(c) || isDigit(c) }

// multiCharOps are the operator lexemes longer than one character, longest
// first so `->>` is not read as `->`.
var multiCharOps = []string{"->>", "<<", ">>", "<=", ">=", "<>", "!=", "||"}

// Tokenize splits s into tokens. It never fails: an unterminated literal or
// comment simply runs to the end of the string, and any unrecognised byte
// becomes a one-byte operator/punctuation token, so tokenization always
// covers the input and offsets always tile it.
func Tokenize(s string) []Token {
	var toks []Token
	i, n := 0, len(s)
	for i < n {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '-' && i+1 < n && s[i+1] == '-':
			j := i + 2
			for j < n && s[j] != '\n' {
				j++
			}
			toks = append(toks, Token{TokComment, i, j})
			i = j
		case c == '/' && i+1 < n && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			j := n
			if end >= 0 {
				j = i + 2 + end + 2
			}
			toks = append(toks, Token{TokComment, i, j})
			i = j
		case c == '{' && i+1 < n && s[i+1] == '{':
			end := macroTokenEnd(s, i)
			if end < 0 {
				// No unescaped closing braces: not an invocation. Fall
				// through to punctuation so one stray brace cannot swallow
				// the rest of the statement.
				toks = append(toks, Token{TokPunct, i, i + 1})
				i++
				continue
			}
			toks = append(toks, Token{TokMacro, i, end})
			i = end
		case c == '\'':
			j := i + 1
			for j < n {
				if s[j] == '\'' {
					if j+1 < n && s[j+1] == '\'' { // '' escape
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			toks = append(toks, Token{TokString, i, j})
			i = j
		case c == '"' || c == '`':
			quote := c
			j := i + 1
			for j < n {
				if s[j] == quote {
					if j+1 < n && s[j+1] == quote { // doubled escape
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			toks = append(toks, Token{TokIdent, i, j})
			i = j
		case c == '[':
			end := strings.IndexByte(s[i+1:], ']')
			j := n
			if end >= 0 {
				j = i + 1 + end + 1
			}
			toks = append(toks, Token{TokIdent, i, j})
			i = j
		case isDigit(c) || (c == '.' && i+1 < n && isDigit(s[i+1])):
			j := numberEnd(s, i)
			toks = append(toks, Token{TokNumber, i, j})
			i = j
		case isWordStart(c):
			j := i + 1
			for j < n && isWordChar(s[j]) {
				j++
			}
			kind := TokIdent
			if isSQLKeyword(s[i:j]) {
				kind = TokKeyword
			}
			toks = append(toks, Token{kind, i, j})
			i = j
		case c == ':' && i+1 < n && isWordStart(s[i+1]):
			j := i + 1
			for j < n && isWordChar(s[j]) {
				j++
			}
			toks = append(toks, Token{TokBind, i, j})
			i = j
		case c == '$' || c == '@':
			if i+1 < n && isWordStart(s[i+1]) {
				j := i + 1
				for j < n && isWordChar(s[j]) {
					j++
				}
				toks = append(toks, Token{TokBind, i, j})
				i = j
				continue
			}
			toks = append(toks, Token{TokOperator, i, i + 1})
			i++
		case c == '?':
			j := i + 1
			for j < n && isDigit(s[j]) {
				j++
			}
			toks = append(toks, Token{TokBind, i, j})
			i = j
		default:
			matched := false
			for _, op := range multiCharOps {
				if strings.HasPrefix(s[i:], op) {
					toks = append(toks, Token{TokOperator, i, i + len(op)})
					i += len(op)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			if strings.IndexByte("+-*/%&|~^", c) >= 0 {
				toks = append(toks, Token{TokOperator, i, i + 1})
			} else {
				toks = append(toks, Token{TokPunct, i, i + 1})
			}
			i++
		}
	}
	return toks
}

// macroTokenEnd returns the offset just past the closing `}}` of the
// invocation starting at i (s[i] == '{'), honoring backslash escapes —
// the same rule parseInvocation uses, so tokenization and invocation
// parsing always agree on where an invocation ends. It returns -1 when
// the text has no unescaped closing braces (not an invocation).
func macroTokenEnd(s string, i int) int {
	for j := i + 2; j < len(s); j++ {
		switch {
		case s[j] == '\\' && j+1 < len(s):
			j++ // escaped byte: skip it
		case s[j] == '}' && j+1 < len(s) && s[j+1] == '}':
			return j + 2
		}
	}
	return -1
}

// numberEnd returns the end offset of a numeric literal starting at i:
// digits, hex prefixes, decimal points and exponents.
func numberEnd(s string, i int) int {
	n := len(s)
	j := i
	if s[j] == '0' && j+1 < n && (s[j+1] == 'x' || s[j+1] == 'X') {
		j += 2
		for j < n && isHex(s[j]) {
			j++
		}
		return j
	}
	for j < n && (isDigit(s[j]) || s[j] == '.') {
		j++
	}
	if j < n && (s[j] == 'e' || s[j] == 'E') {
		k := j + 1
		if k < n && (s[k] == '+' || s[k] == '-') {
			k++
		}
		if k < n && isDigit(s[k]) {
			j = k
			for j < n && isDigit(s[j]) {
				j++
			}
		}
	}
	return j
}

func isHex(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
