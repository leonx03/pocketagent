# shellcheck shell=sh
# pocketagent: open the start menu once, on the first console.
# Other consoles (Alt+F2 ... Alt+F6) are plain shells, for you next to the agent.

# The live system is rebuilt from the image at every boot; self-updates only waste the download.
export DISABLE_AUTOUPDATER=1

# Debian leaves the sbin directories out of a normal user's PATH. On a rescue stick the user
# and the agent need them: pa-diskguard, smartctl, parted, blkid, nvme.
case ":$PATH:" in
	*:/usr/local/sbin:*) ;;
	*) export PATH="$PATH:/usr/local/sbin:/usr/sbin:/sbin" ;;
esac

if [ "$(tty 2>/dev/null)" = /dev/tty1 ] && [ -z "${POCKETAGENT_MENU:-}" ] && [ "$(id -u)" -ne 0 ]; then
	export POCKETAGENT_MENU=1
	pocketagent
fi
