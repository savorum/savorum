# Resource lifecycle

Read this before you add a resource that can be trashed or that holds assets.
It covers the rules that span several packages. Retention windows for API
clients are documented at [api.savorum.app](https://api.savorum.app/).

## Trash, restore, and permanent deletion

Restorable user resources share one lifecycle:

```text
active -> trash -> deleted permanently
            |
            +----> restored
```

The product and API call these actions **Trash**, **Restore**, and **Delete
permanently**. Single-resource and bulk operations follow the same rules.

- Trash and restore each create a retained revision. Trash hides the resource
  from lists, searches, and reads but keeps everything needed to restore it.
- Permanent deletion is only available from trash. It removes the resource,
  its revisions, and data only it owns. It never deletes asset bytes directly;
  it marks them orphaned.
- Emptying trash names every reviewed resource and revision. One stale or
  invalid target fails the whole batch.

New operations record the closest existing revision cause and describe
themselves in import history or the audit log.

## Background jobs

Imports, bulk mutations, and exports share a bounded worker pool. Each workflow
restores the initiating actor and library and applies its own recovery rules.
An automated import keeps the same job ID through preview, review, and commit.
The commit transaction records the selected items and the request receipt
together. The common job ETag tracks state and item progress. Import history
retains its detailed results after the transfer preview expires.

## Import jobs

| State | Can become |
| --- | --- |
| `pending` | `running`, `cancelled`, `failed`, `interrupted` |
| `running` | `completed`, `completed-with-errors`, `cancelled`, `failed`, `interrupted` |
| `completed-with-errors`, `cancelled`, `failed`, `interrupted` | `pending` when resumed, or `completed-with-errors` when no recipe can run again |
| `completed` | nothing |

Storage refuses any other change, so a late cancellation can't overwrite a
finished import.

Resumed import work uses the job's duplicate policy, not any per-recipe
choice. After a restart, Savorum can't prove an interrupted batch didn't
already commit.

## Asset reachability

Garbage collection removes an asset only after its orphan grace period and only
when no retained object references it. It rechecks that inside the write
transaction that deletes it. The grace period starts when the last reference
disappears.

The `retained_asset_references` view in SQLite is the single definition of what
retains an asset:

- recipe revision assets
- current book covers
- retained book-revision covers
- recipe source attachments
- import baseline assets

Asset registration and reattachment, orphan candidate selection, the
transactional deletion recheck, orphan marking, and storage reporting all read
that view.

Adding a reference clears the asset's orphan timestamp. Removing the last
reference, by permanent deletion or by replacing an import baseline, sets the
timestamp to the removal time.

If you add another historical resource that can hold assets, add its reference
to the view, follow both timestamp rules where it is written, and extend the
lifecycle tests.
