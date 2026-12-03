# Shared golden corpus

The server, the web client, and the native apps read the same cases from these
files. Each test runs every case in a file, so a new case needs no test change.
The native apps copy the folder and check that their copy matches.

| File | Covers | Run by |
| --- | --- | --- |
| `units.json` | Unit labels, the separator between an amount and its unit, written numbers, unit presentation, quantity text | Server, web, native |
| `microwave.json` | Microwave time estimates for another oven power | Server, web, native |
| `searchgrammar.json` | Library search query tokens | Server, web, native |
| `ingredient-choice.json` | Ingredient lines with alternatives | Web, native |
| `step-timing.json` | Whether a step timing adds information to the step text | Server, web, native |
| `grocery-queue.json` | The [offline grocery queue](../../docs/reference/offline-grocery-queue.md) | Web, native |

Amounts are canonical rationals such as `3/2`. Presentation modes:

- `authored`: the amount as written, converted only when the system differs
  from the original.
- `scaled`: the amount after scaling, always normalized to a kitchen measure.
