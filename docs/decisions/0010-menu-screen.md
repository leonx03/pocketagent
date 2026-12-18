# 0010: The start menu's screen is a small Go program on the plain console

- Status: proposed
- Date: 2026-12-18

## Context

The start menu (`pocketagent`) was one whiptail list with every feature as a line: four
agents, the vault, the local model, installers, the workshop, network, VPN and more, under
seven lines of status. The owner's prototype ("pocketagent stick menu", 2026-12-18) shows
what it should look like instead: a status bar at the top, the menu on the left, and on the
right a pane with the selected item's details and its actions, opening on "Unlock" when the
stick has a locked vault.

The menu has to work wherever the stick boots: with Secure Boot on, on Debian's signed
kernel, with or without a graphics driver (the boot menu's "basic graphics" entry boots with
`nomodeset`), on an old BIOS in 80x25 VGA text mode, and over SSH for remote help.

## Decision

1. **`pa-menu` (setup/menu, Go) draws the menu and returns the choice.** The pocketagent
   script describes the menu in a small line format (status, items, text, cards, actions;
   see `setup/menu/spec.go`), runs `pa-menu` and acts on the id it prints. All the logic
   stays in the scripts.
2. **Only the console's own means**: the 8 basic colours plus bold, line-drawing characters
   in a UTF-8 locale and ASCII otherwise, a layout that fits 80x25 and grows with the screen.
   No framebuffer graphics, no kmscon, no desktop or browser: nothing that depends on the
   graphics driver, and nothing new to sign for Secure Boot.
3. **No TUI framework.** `pa-menu` uses `golang.org/x/term`, which `pocketagent-setup`
   already depends on, and draws the screen itself. Less code to trust on a stick that
   holds sign-ins, and the layout is unit tested at several screen sizes.
4. **whiptail stays as the fallback.** When `pa-menu` is missing, finds no terminal or a
   screen smaller than 60x16, or gets a bad description, the script shows the same menu as
   one whiptail list, built from the same description.
5. It lives in the `setup` Go module so it shares its CI (gofmt, vet, tests) and build
   (`scripts/build-setup.sh`), but it is only built for Linux and only goes into the live
   system, not onto the POCKETAGENT partition.

## Consequences

- The menu looks the same with and without a graphics driver; it does not get truecolor
  or a bundled font. kmscon (roadmap M5) can come later without changing `pa-menu`.
- Richer panes (the model list with its advice, the workshop's verdicts) are the next step:
  they need the scripts to print those as menu lines, not new drawing code.
- The image build needs `setup/dist/pa-menu-linux-amd64`; `scripts/check-iso.sh` checks it.
