// Package recipequery compiles a library search into SQL over
// library_recipes. It owns what a search means: which recipes match, their
// order, and the per-reader values that filters, sorts, and summaries read. It
// runs no queries.
package recipequery

import "strings"

// Fragment is SQL text with the arguments for its placeholders, in order.
// Composing fragments keeps every placeholder beside its argument.
type Fragment struct {
	SQL  string
	Args []any
}

// SQL makes a fragment from text and the arguments for its placeholders.
func SQL(text string, args ...any) Fragment {
	return Fragment{SQL: text, Args: args}
}

// Concat joins fragments end to end.
func Concat(parts ...Fragment) Fragment {
	return join("", parts)
}

// And joins conditions that must all hold.
func And(conditions ...Fragment) Fragment {
	if len(conditions) == 0 {
		return SQL("1")
	}

	return join(" AND ", conditions)
}

func or(conditions ...Fragment) Fragment {
	return Concat(SQL("("), join(" OR ", conditions), SQL(")"))
}

func not(condition Fragment) Fragment {
	return Concat(SQL("NOT ("), condition, SQL(")"))
}

func join(separator string, parts []Fragment) Fragment {
	var (
		text strings.Builder
		args []any
	)

	for index, part := range parts {
		if index > 0 {
			text.WriteString(separator)
		}

		text.WriteString(part.SQL)
		args = append(args, part.Args...)
	}

	return Fragment{SQL: text.String(), Args: args}
}

// Placeholders lists n placeholders for an IN list.
func Placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
