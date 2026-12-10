package macroopt

// SQL reserved keywords, by the rule the optimizer enforces: a macro MAY
// contain keywords, but MUST NOT consist exclusively of them. The set is
// SQLite's complete 147-element keyword list (https://www.sqlite.org/lang_keywords.html,
// retrieved 2026-12-10) — the dialect every metric statement runs under —
// kept here so keyword recognition needs no parser. Recognition is
// deliberately conservative in one direction only: a bare word that is a
// keyword is classified as such wherever it appears, which can only ever
// REJECT a candidate that is nothing but keywords and punctuation — a
// fragment with any identifier, literal, placeholder or operator in it is
// judged on its content, never on the keywords it carries.
var sqlKeywords = map[string]bool{
	"ABORT": true, "ACTION": true, "ADD": true, "AFTER": true, "ALL": true,
	"ALTER": true, "ALWAYS": true, "ANALYZE": true, "AND": true, "AS": true,
	"ASC": true, "ATTACH": true, "AUTOINCREMENT": true, "BEFORE": true,
	"BEGIN": true, "BETWEEN": true, "BY": true,
	"CASCADE": true, "CASE": true, "CAST": true, "CHECK": true, "COLLATE": true,
	"COLUMN": true, "COMMIT": true, "CONFLICT": true, "CONSTRAINT": true,
	"CREATE": true, "CROSS": true, "CURRENT": true, "CURRENT_DATE": true,
	"CURRENT_TIME": true, "CURRENT_TIMESTAMP": true, "DATABASE": true,
	"DEFAULT": true, "DEFERRABLE": true, "DEFERRED": true, "DELETE": true,
	"DESC": true, "DETACH": true, "DISTINCT": true, "DO": true, "DROP": true,
	"EACH": true, "ELSE": true, "END": true, "ESCAPE": true, "EXCEPT": true,
	"EXCLUDE": true, "EXCLUSIVE": true, "EXISTS": true, "EXPLAIN": true,
	"FAIL": true, "FILTER": true, "FIRST": true, "FOLLOWING": true, "FOR": true,
	"FOREIGN": true, "FROM": true, "FULL": true, "GENERATED": true, "GLOB": true,
	"GROUP": true, "GROUPS": true, "HAVING": true, "IF": true, "IGNORE": true,
	"IMMEDIATE": true, "IN": true, "INDEX": true, "INDEXED": true,
	"INITIALLY": true, "INNER": true, "INSERT": true, "INSTEAD": true,
	"INTERSECT": true, "INTO": true, "IS": true, "ISNULL": true, "JOIN": true,
	"KEY": true, "LAST": true, "LEFT": true, "LIKE": true, "LIMIT": true,
	"MATCH": true, "MATERIALIZED": true, "NATURAL": true, "NO": true, "NOT": true,
	"NOTHING": true, "NOTNULL": true, "NULL": true, "NULLS": true, "OF": true,
	"OFFSET": true, "ON": true, "OR": true, "ORDER": true, "OTHERS": true,
	"OUTER": true, "OVER": true, "PARTITION": true, "PLAN": true, "PRAGMA": true,
	"PRECEDING": true, "PRIMARY": true, "QUERY": true, "RAISE": true,
	"RANGE": true, "RECURSIVE": true, "REFERENCES": true, "REGEXP": true, "REINDEX": true,
	"RELEASE": true, "RENAME": true, "REPLACE": true, "RESTRICT": true,
	"RETURNING": true, "RIGHT": true, "ROLLBACK": true, "ROW": true, "ROWS": true,
	"SAVEPOINT": true, "SELECT": true, "SET": true, "TABLE": true, "TEMP": true, "TEMPORARY": true,
	"THEN": true, "TIES": true, "TO": true, "TRANSACTION": true, "TRIGGER": true,
	"UNBOUNDED": true, "UNION": true, "UNIQUE": true, "UPDATE": true,
	"USING": true, "VACUUM": true, "VALUES": true, "VIEW": true, "VIRTUAL": true,
	"WINDOW": true, "WITH": true, "WITHOUT": true, "WHEN": true, "WHERE": true,
}

// isSQLKeyword reports whether a bare word is a SQL keyword (case-insensitive).
func isSQLKeyword(word string) bool {
	if word == "" {
		return false
	}
	upper := make([]byte, len(word))
	for i := 0; i < len(word); i++ {
		c := word[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		upper[i] = c
	}
	return sqlKeywords[string(upper)]
}

// keywordOnly reports the spec's forbidden shape: a fragment whose SQL
// content is nothing but keywords and punctuation. Keywords are legitimate
// content — `WHERE match_id = ?` and `COUNT(*) FILTER (WHERE is_kill = 1)`
// both pass because they carry identifiers, literals, operators or
// placeholders as structure — but a fragment that is nothing but
// `SELECT DISTINCT FROM WHERE` (with or without parameter slots) carries
// no structure a macro could abstract and is rejected.
func keywordOnly(toks []Token) bool {
	hasKeyword := false
	for _, t := range toks {
		switch t.Kind {
		case TokKeyword:
			hasKeyword = true
		case TokIdent, TokNumber, TokString, TokBind, TokOperator:
			return false
		case TokMacro, TokComment, TokPunct:
			// Not content: a parameter slot or punctuation neither
			// disqualifies the fragment nor gives it structure.
		}
	}
	return hasKeyword
}
