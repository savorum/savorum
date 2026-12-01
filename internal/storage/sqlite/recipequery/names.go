package recipequery

import "github.com/savorum/savorum/internal/library"

// name applies library.NormalizeName, the one equality for names, inside SQL.
func name(expression string) string {
	return "savorum_name(COALESCE(CAST(" + expression + " AS TEXT), ''))"
}

func nameEquals(expression, value string) Fragment {
	return SQL(name(expression)+" = ?", library.NormalizeName(value))
}

func nameContains(expression, value string) Fragment {
	return SQL("instr("+name(expression)+", ?) > 0", library.NormalizeName(value))
}
