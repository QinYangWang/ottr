---
name: mygo-automation
description: Drive a running MyGo app's native UI elements, send pointer, wheel, key and text input, choose application menu items, wait for UI state and capture screenshots. Use for real-window Ottr E2E verification rather than headless ui.Tester checks.
---

This is a discovery stub, not the usage guide. Before running a
`mygo-automation` command, load the workflow bundled with the installed CLI:

```bash
mygo-automation skills
```

Do not probe first with `--help` or `--version`. If the command is missing,
install the version pinned by Ottr from the repository root:

```bash
go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation
```

For Ottr's existing isolated real-window journey, prefer
`scripts/e2e-macos.sh --keep` over creating a second app driver. Read
`.agents/skills/verify-ottr/SKILL.md` for evidence and cleanup requirements.
