#!/bin/sh
# Builds the toolchain Mach-O fixtures of the machoedit tests with Apple's
# clang and lipo: sh build.sh <out dir>. The tests read the stored files and
# need no toolchain; this records where they came from.
set -eu
out=$1
mkdir -p "$out"
tmp=$(mktemp -d)
cd "$tmp"

printf 'int foo(void){return 42;}\n' > foo.c
printf 'int foo(void);\nint main(void){return foo();}\n' > main.c
printf '<?xml version="1.0"?><plist version="1.0"><dict><key>com.apple.security.cs.allow-jit</key><true/></dict></plist>\n' > ent.plist

dylib() { clang -arch "$1" -dynamiclib -install_name /build/lib/libfoo.dylib "$2" -o "$3" foo.c; }

dylib arm64 -Wl,-rpath,/build/rp arm64
dylib x86_64 -Wl,-rpath,/build/rp x86_64
dylib x86_64 -Wl,-w x86_64_norpath
dylib arm64 -Wl,-headerpad,0 arm64_pad0

cp arm64 arm64_runtime
codesign --force -s - --options runtime --entitlements ent.plist arm64_runtime

clang -arch arm64 -o exe_arm64 main.c arm64

lipo -create arm64 x86_64 -output fat
lipo -create arm64 x86_64 -fat64 -output fat64
lipo -create arm64 x86_64_norpath -output fat_norpath

for f in arm64 x86_64 arm64_pad0 arm64_runtime exe_arm64 fat fat64 fat_norpath; do
	cp "$f" "$out/$f.macho"
done
rm -rf "$tmp"
