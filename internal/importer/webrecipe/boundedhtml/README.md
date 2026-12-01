# Bounded HTML tree construction

This package maintains a guarded copy of the HTML5 tree builder from
`golang.org/x/net/html`. `parse.go`, `const.go`, `foreign.go`, `doctype.go`,
and `stack.go` originate from `html/{parse,const,foreign,doctype,node}.go`.
`LICENSE` preserves its BSD license. `rawtext.go` skips oversized raw-text
elements at their HTML boundaries. The tree builder selects the raw-text state;
script escape states follow the pinned tokenizer.

Public nodes, tokens, atoms, and the tokenizer come from the linked dependency.
The package supports whole documents with scripting enabled; fragment parsing
and upstream parser options are omitted. A raw-text observer can read source
bodies without allocating HTML token buffers for them.

`guard.go` owns the resource guards the builder calls before it allocates,
copies, or attaches nodes.

`upstream.go` records the SHA-256 digests of the audited upstream `html/` files.
A test hashes those files from the linked `golang.org/x/net` module and fails
only when one of them changes. When it fails, compare the changed file against
this package, keep the guards when porting upstream changes, and update its
digest in `upstream.go`. The differential test fixtures and their license are in
`testdata/`.
