# Ideas

## Built-in helpers for common steps

Plain `run:` shell covers everything, but some jobs come up again and again and
are fragile in shell (a `sed` whose regex stops matching silently does nothing).
Add small built-in helpers for them, each with its own check built in:

- **line in file**: make sure this line exists in this file (add it if missing).
- **file content**: this file should have exactly this content (from the recipe
  or a file in the repo); rewrite it if it differs.

Example: enabling `[multilib]` in `/etc/pacman.conf` for Steam is today

```
check: pacman-conf --repo-list | grep -qx multilib
run:   sed -i '/^#\[multilib\]/,/^#Include/ s/^#//' /etc/pacman.conf
```

and could become a "line in file" helper instead.

Only add a helper once the same pattern keeps showing up in recipes.
