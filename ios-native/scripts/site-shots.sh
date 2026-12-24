#!/bin/zsh
# The phone shots on alma.now: agents, an agent's question and Today, light
# and dark, at the size of website/assets/site/ios-*.webp (603 × 1311).
# Usage: site-shots.sh <Alma.app built for the simulator> <output folder>
# Then, for each: cwebp -q 86 -resize 603 1311 <name>.png -o <name>.webp
set -euo pipefail
export DEVELOPER_DIR=${SITE_DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}
APP=$1 OUT=$2 NAME=siteshot-17pro
mkdir -p $OUT
id() { xcrun simctl list devices available | grep -F "    $NAME (" | head -1 | sed -E 's/.*\(([0-9A-F-]{36})\).*/\1/' || true }
udid=$(id)
if [[ -z $udid ]]; then
  udid=$(xcrun simctl create $NAME com.apple.CoreSimulator.SimDeviceType.iPhone-17-Pro)
  xcrun simctl boot $udid; xcrun simctl bootstatus $udid -b >/dev/null
  # The status bar's clock follows the simulator's own region, not the app's.
  xcrun simctl spawn $udid defaults write -g AppleLanguages -array en
  xcrun simctl spawn $udid defaults write -g AppleLocale en_US
  xcrun simctl shutdown $udid
fi
xcrun simctl boot $udid 2>/dev/null || true
xcrun simctl bootstatus $udid -b >/dev/null
xcrun simctl install $udid $APP
bid=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' $APP/Info.plist)
xcrun simctl status_bar $udid override --time 9:41 --batteryState discharging --batteryLevel 100 --cellularBars 4 --wifiBars 3 --dataNetwork wifi
shot() { # name, appearance, seconds to settle, the screen's own env
  local out=$OUT/$1-$2.png wait=$3; shift 3
  xcrun simctl terminate $udid $bid 2>/dev/null || true
  # Not the Christmas egg, whatever the day.
  env SIMCTL_CHILD_ALMA_DEV_PAIR="alma://connect?u=http://127.0.0.1:9" SIMCTL_CHILD_ALMA_DEV_NO_SAFE_MODE=1 \
    SIMCTL_CHILD_ALMA_DEV_SITE=1 SIMCTL_CHILD_ALMA_DEV_CHRISTMAS=1764600000 "$@" \
    xcrun simctl launch $udid $bid -AppleLanguages '(en)' -AppleLocale en_US >/dev/null
  sleep $wait
  # The simulator draws the Dynamic Island in some shots and not in others:
  # take it again until it is out (the pixel at its middle is pure black).
  local try
  for try in {1..6}; do
    xcrun simctl io $udid screenshot $out >/dev/null 2>&1
    sips -s format bmp -c 2 2 --cropOffset 144 602 $out --out $OUT/.px.bmp >/dev/null 2>&1
    [[ $(tail -c 4 $OUT/.px.bmp | xxd -p) == 000000ff ]] || break
    sleep 5
  done
  rm -f $OUT/.px.bmp
}
for mode in light dark; do
  xcrun simctl ui $udid appearance $mode
  sleep 1
  shot agents $mode 8 SIMCTL_CHILD_ALMA_DEV_SCREEN=herdr
  shot agent-ask $mode 8 SIMCTL_CHILD_ALMA_DEV_SCREEN=herdr SIMCTL_CHILD_ALMA_DEV_HERDR_OPEN=p1 SIMCTL_CHILD_ALMA_DEV_HERDR_APPROVAL=ask
  shot today $mode 6 SIMCTL_CHILD_ALMA_DEV_SCREEN=today SIMCTL_CHILD_ALMA_DEV_TODAY=site
done
xcrun simctl terminate $udid $bid 2>/dev/null || true
xcrun simctl shutdown $udid
ls $OUT
