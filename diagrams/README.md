# Diagrams

`en/` holds the current diagrams; the files in this folder are the Russian originals of the
context and use-case diagrams, kept because the report cites them.

| Diagram | Files | Source |
|---|---|---|
| Context | `01-context.*` | edit the `.drawio` in diagrams.net; the SVG and PNG are exports of the same geometry |
| Use cases | `02-use-cases.*` | same |
| Containers (architecture v2, gRPC) | `03-components.*` | generated: `node scripts/diagram_components.mjs` writes the `.drawio` and `.svg` here and in `en/`; the PNG is the SVG rendered by headless Chrome. Change the script, not the files |

`docs/07-architecture.md` ("Containers") explains the container diagram.
