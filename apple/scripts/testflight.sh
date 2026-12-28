#!/bin/sh
# Builds a release archive and uploads it to App Store Connect for TestFlight:
# testflight.sh [ios|mac], ios if nothing is given.
# Uses the Apple account signed in to Xcode; the team comes from Local.xcconfig, the version from
# project.yml. The build number is the current time, so every upload is newer than the last.
set -eu
case "${1:-ios}" in
ios) scheme=Doggofon platform=iOS ;;
mac) scheme=DoggofonMac platform=macOS ;;
*) echo "usage: $0 [ios|mac]" >&2; exit 2 ;;
esac
cd "$(dirname "$0")/.."
out="$(mktemp -d)"
build="$(date +%Y%m%d%H%M)"
xcodegen generate --quiet
xcodebuild -project Doggofon.xcodeproj -scheme "$scheme" -configuration Release -destination "generic/platform=$platform" \
	-derivedDataPath "build-$platform" -archivePath "$out/Doggofon.xcarchive" -allowProvisioningUpdates CURRENT_PROJECT_VERSION="$build" archive
xcodebuild -exportArchive -archivePath "$out/Doggofon.xcarchive" -exportOptionsPlist scripts/ExportOptions.plist \
	-exportPath "$out/export" -allowProvisioningUpdates
echo "Uploaded build $build. It shows up in TestFlight after Apple has processed it (a few minutes)."
