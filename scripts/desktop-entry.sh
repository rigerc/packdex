#!/bin/sh
# Adds the installed desktop app to the application menu of a Linux desktop, or
# takes it out. Does nothing on other systems.
# Usage: desktop-entry.sh install|remove <prefix> [destdir]
set -eu
cd "$(dirname "$0")/.."

action=${1:-}
prefix=${2:-}
destdir=${3:-}
case "$action" in
install | remove) ;;
*)
	sed -n '4s/^# //p' "$0" >&2
	exit 2
	;;
esac
case "$prefix" in
/*) ;;
?*) prefix=$PWD/$prefix ;; # from the root of the repository, as make has it
*)
	echo "desktop-entry: no prefix" >&2
	exit 2
	;;
esac
[ "$(uname -s)" = Linux ] || exit 0

# The name of the program: a desktop finds the entry of a window by it.
id=packdex-desktop
entry=$destdir$prefix/share/applications/$id.desktop
theme=$destdir$prefix/share/icons/hicolor
icon=$theme/scalable/apps/$id.svg

if [ "$action" = remove ]; then
	rm -f "$entry" "$icon"
	exit 0
fi

# These have a meaning of their own in Exec, even between quotes.
case "$prefix" in
*[\"\`\$\\%]*)
	echo "desktop-entry: no menu entry, for the prefix has one of \" \` \$ \\ %: $prefix" >&2
	exit 0
	;;
esac
install -d "${entry%/*}" "${icon%/*}"
install -m 0644 assets/icon.svg "$icon"
# The whole path, for a desktop may not have the folder in its PATH.
cat >"$entry" <<EOF
[Desktop Entry]
Type=Application
Name=packdex
Comment=Build, update and play Minecraft modpacks
Exec="$prefix/bin/$id"
Icon=$id
Terminal=false
Categories=Game;
StartupWMClass=$id
EOF
chmod 0644 "$entry"
# A cache of the theme that is older than its folder is not used.
touch "$theme"
