# lazy-tmux developer wiki

Choose the narrowest route that answers the question. Nothing is required reading in sequence.

| Task | Start here |
| --- | --- |
| Find a command, type, option or alias | [Entity index](entities.md) |
| Explain an error, skipped command or missing session | [Symptom index](symptoms.md) |
| Understand state ownership or trace a session | [Architecture](architecture.md) · [capture](architecture.md#capture) · [restore](architecture.md#restore) · [autosave](architecture.md#autosave) |
| Change snapshot JSON, scrollback or recover an index | [Storage](storage.md) · [index recovery](storage.md#recover-a-missing-or-corrupt-index) · [incomplete saves](storage.md#distinguish-incomplete-saves-from-incomplete-restores) |
| Work on agent identity, hooks, status or resume | [Integrations](integrations.md) · [add a provider](integrations.md#add-a-provider) · [replay policy](architecture.md#replay-policy) |
| Change TUI, fzf, sorting or mutations | [Picker](picker.md) · [actions](picker.md#actions-and-crud) |
| Extend CLI or TOML | [Commands](development.md#commands) · [configuration](development.md#configuration) |
| Build, test, check compatibility or publish docs | [Development](development.md) · [validation](development.md#validation) · [delivery](development.md#delivery) |
| Check why behavior changed or what regressed | [Decisions and historical evidence](decisions.md) |
| Update this wiki | [Maintenance and checks](maintenance.md) |

For end users: [project README](../README.md) and [public manual](https://lazy-tmux.xyz). The [site source](src/routes.tsx) shares this directory but does not render these wiki pages.
