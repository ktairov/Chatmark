# Workspace skills

A skill is a folder at `.chatmark/skills/<id>/` with a `SKILL.md` file. The folder name is the stable ID. The file contains YAML frontmatter with `name` and `description`, followed by Markdown instructions.

```text
.chatmark/skills/example/
  SKILL.md
  references/
  assets/
  scripts/
```

Open **Settings → Skills** to browse packages, read their instructions, and review package files. Use the same screen to create, edit, duplicate, import, export, or move a skill to Trash. You can also copy a package into the workspace and refresh the list.

## Apply a skill

Open the skill picker in the composer. Choose **Next reply** to apply a skill to one generation, or **This conversation** to keep it selected in the chat. The selected skills appear in the composer and can be removed or moved between scopes. Scheduled tasks have their own skill selection. Chatmark requires an explicit selection.

The built-in **Compact** package is installed once per workspace and follows the same selection flow. It asks for a detailed Markdown handoff you can reuse in another conversation.

## Skill tools and package files

`list_skills` discovers packages. `read_skill` returns the full Markdown and a revision for inspection or editing. `create_skill` creates a new package. `update_skill` requires the revision last read from disk, so a concurrent edit produces a conflict instead of silently overwriting the package.

A selected skill can refer to package files. Enable Workspace tools when the model needs to read a referenced resource. Scripts in a skill package are files that can be inspected. Selecting the skill does not execute them. The package's instructions do not grant additional file or mutation permissions.
