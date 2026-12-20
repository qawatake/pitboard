#!/bin/sh
# update-mermaid.sh: copy the Mermaid build that third_party/mermaid's
# lockfile pins into internal/web/mermaid/, where it is embedded. Run it
# (sh scripts/update-mermaid.sh) after the version in
# third_party/mermaid/package.json is raised (by hand, salver or
# Dependabot); go test (TestMermaidMatchesLockfile) fails until it is.
# Nothing of the package is run: scripts are off (.npmrc and the flag), and
# only its own prebuilt dist/mermaid.min.js is taken, with its licenses.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
src="$root/third_party/mermaid"
dst="$root/internal/web/mermaid"
cd "$src"
npm ci --ignore-scripts --no-audit --no-fund
mkdir -p "$dst"
cp node_modules/mermaid/dist/mermaid.min.js "$dst/mermaid.min.js"
cp node_modules/mermaid/LICENSE "$dst/LICENSE"
cp node_modules/mermaid/THIRD_PARTY_NOTICES "$dst/THIRD_PARTY_NOTICES"
v=$(node -p 'require("./node_modules/mermaid/package.json").version')
echo "mermaid $v -> internal/web/mermaid/ ($(wc -c <"$dst/mermaid.min.js" | tr -d ' ') bytes)"
# What the test checks against: the embedded file (a hand edit fails) and
# the lockfile it was copied from (a lockfile changed without copying
# again fails, also when only a dependency of mermaid moved: the build
# holds its own copies of them).
{
	(cd "$dst" && shasum -a 256 mermaid.min.js)
	(cd "$src" && shasum -a 256 package-lock.json)
} >"$dst/mermaid.min.js.sha256"
