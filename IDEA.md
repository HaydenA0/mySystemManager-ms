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

## Small labels, composed with `needs`

A label can be nothing but a list of other labels:

```
qemu:
  check: pacman -Q qemu-full
  run:   pacman -S --needed --noconfirm qemu-full

libvirt: needs qemu
  ...

virtualization: needs qemu libvirt virt-manager
```

`ms install qemu` runs only qemu; a later `ms install virtualization` skips qemu
because its check already passes. One file per label (`labels/qemu`,
`labels/virtualization`, ...) so adding something is adding a small file, and
`ls labels/` shows everything mysystem knows.

## Adding things easily

- **Plain packages need no file.** `ms install gammastep` with no
  `labels/gammastep` treats it as a pacman package (check `pacman -Q`, run
  `pacman -S`) and records it for you (a `packages` list or a stub file).
  Real label files are only for things with more to them than the package.
- **Config files are captured, not scripted.** Edit the file by hand once, then
  `ms track /etc/pacman.conf`: ms copies it into the repo and adds a "file
  content" step. Do it by hand once, then capture it; no hand-written `sed`.

## Forgotten things must never be wiped

Example: gammastep installed with plain `pacman -S`, never added to a label.
Before any "config is the whole truth" mode:

- **`ms adopt` / `ms status` shows drift**: compare `pacman -Qqe` with the
  labels and list leftovers ("gammastep is in no label: add / ignore / remove?").
- **Nothing outside the config is removed silently.** It's "unknown", not "to
  delete". Removal only for things explicitly marked remove, with the full list
  shown and confirmed first.
- **Optional pacman hook** (`/etc/pacman.d/hooks/`) logging installs made
  outside ms, so `ms adopt` picks them up.

## Problems

### Folding in `ms` can hide what needs attention

`ms` shows only the first 3 parts under a label, then `... N more`. If one of
the hidden parts is the one that's not done, the label says `not done` but the
cause is behind the `...`, and you have to run `ms <label>` to find it.

Fix for later: fold only the parts that are done, and always show the ones that
aren't (`... 4 more, all done`).

## Remember an unfinished step

If ms is stopped in the middle of a step (Ctrl+C, power cut, crash), rerunning
already resumes: finished steps pass their check and are skipped. But nothing
tells you where it stopped. Before each step, write down "running step 2 of
libvirt" and clear it after; if the next run finds the note, warn:

```
last run stopped during libvirt step 2: "systemctl enable --now libvirtd"; rerunning it
```

Goes with a rule for writing labels: every `run:` must be safe to run twice
(`pacman -S --needed`, "start the network only if it isn't active"), since an
interrupted step will be run again.
