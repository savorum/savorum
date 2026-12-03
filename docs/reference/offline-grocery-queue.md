# Offline grocery queue

Clients keep grocery edits on the device until the server accepts them. The
web client and the native apps follow the rules below, and both run the vectors
in [`testdata/golden/grocery-queue.json`](../../testdata/golden/grocery-queue.json).

## Queue

The queue is an ordered list of changes in the shape the
`POST /api/v1/shopping/lists/{list_id}/changes` endpoint accepts. A batch of
additions is one queued `add` whose `additions` list the new items. A change
*touches* its `item_id` and each item in `merge_item_ids`. A batch of additions
touches each item in `additions`.

Clients send the queue in order, one change at a time, and never reorder it.

| Change | `base_revision` when queued |
| --- | --- |
| `add` | `0` |
| `edit`, `remove`, `restore` | the item's revision in the list as shown |
| `move`, `merge`, `split` | the list's revision |

## Showing the list

The list a person sees is the last server copy with every queued change applied
in order:

- `add` appends a blank row for an item the list does not have, then applies
  the change's fields. Each addition in a batch does the same.
- `edit` sets each field the change carries: `name`, `buy`, `note`,
  `category`, `bought`.
- `remove` marks the row deleted; `restore` clears the mark.
- `move` takes the row out and puts it after `after_item_id`, or first when that
  row is absent.
- `merge` appends each merged row's sources to the target, joins non-empty
  `buy` and `needed` values with ` + `, adds each merged note line the target
  does not already have, and marks the merged row deleted.
- `split` changes nothing until the server answers.

A change for an item the list does not have, other than `add`, changes nothing.

## Acknowledgement

When the server accepts a change it returns the list. The client removes the
change from the queue and updates `base_revision` for each remaining change
that touches the same item. A `move`, `merge`, or `split` takes
`response.revision`. Other changes take the response's `applied_revision`,
then the item's revision in the response if absent, then `0` if neither is
present.

## Conflict

A `409 Conflict` stops the queue. The client refreshes the list before
resolving the change. The person can keep their change or the server's copy.
A client that decides without asking, such as the watch, keeps its change only
when the server still differs from it.

Let *row* be the conflicting item in the server's current list.

To keep the server's copy, the client removes the change.

To keep their change, the client replaces it, in the same position, with a
retry under a new change ID:

| Change | Row absent | Row deleted | Row present |
| --- | --- | --- | --- |
| `move`, `merge`, `split` | dropped | dropped | retried with the list's revision |
| `remove` | dropped | dropped | retried with the row's revision |
| `restore` | dropped | retried with the row's revision | retried with the row's revision |
| `edit` | added as a new item | added as a new item | retried with the row's revision |
| `add` without `additions` | added as a new item | added as a new item | an `edit` of the row with the row's revision |
| `add` with `additions` | additions added again under new item IDs | additions added again under new item IDs | additions added again under new item IDs |

A change *added as a new item* becomes an `add` with a new item ID and
`base_revision` `0`. It keeps the fields it carries and takes any missing
`name`, `buy`, `note`, and `category` from the row as the person saw it before
resolving.

Either way, for each item the conflicting change touched, every remaining
change that touches the item then takes the item's revision in the server's
list as `base_revision`, or the list's revision for `move`, `merge`, and
`split`, or `0` when the list does not have the item. When the retry adds an
item under a new ID, those changes are retargeted to the new ID instead and
take `0`, so they follow the retry.

## Vectors

Each vector gives the server's list, the queue, and one step: `overlay`,
`acknowledge`, or `resolve`. A retry takes new IDs from `new_ids` in order: its
change ID first, then a new item ID when it adds the item again, or one ID for
each addition added again. A dropped change takes none.
