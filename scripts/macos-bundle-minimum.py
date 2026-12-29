#!/usr/bin/env python3
"""Report and stamp the true macOS floor of a packaged arm64 application."""
import argparse
import pathlib
import plistlib
import re
import subprocess

MACH_O_MAGICS = {bytes.fromhex(x) for x in ('feedface','feedfacf','cefaedfe','cffaedfe','cafebabe','bebafeca','cafebabf','bfbafeca')}

def version_tuple(value):
    return tuple(int(part) for part in value.split('.'))

def macos_minima(output):
    # vtool emits LC_BUILD_VERSION/minos or LC_VERSION_MIN_MACOSX/version.
    result = []
    for block in re.split(r'(?m)^\s*Load command \d+\s*$', output):
        if 'LC_BUILD_VERSION' in block and re.search(r'(?m)^\s*platform\s+MACOS\s*$', block):
            result.extend(re.findall(r'(?m)^\s*minos\s+(\d+(?:\.\d+)+)\s*$', block))
        elif 'LC_VERSION_MIN_MACOSX' in block:
            result.extend(re.findall(r'(?m)^\s*version\s+(\d+(?:\.\d+)+)\s*$', block))
    return result

def inspect_bundle(app):
    contents = app / 'Contents'
    plist = contents / 'Info.plist'
    with plist.open('rb') as stream:
        info = plistlib.load(stream)
    declared = str(info['LSMinimumSystemVersion'])
    maxima = [(version_tuple(declared), declared, 'Info.plist')]
    count = 0
    for root in (contents / 'MacOS', contents / 'Frameworks'):
        if not root.exists():
            continue
        for file in sorted(root.rglob('*')):
            if not file.is_file() or file.is_symlink():
                continue
            with file.open('rb') as stream:
                if stream.read(4) not in MACH_O_MAGICS:
                    continue
            build = subprocess.check_output(['vtool','-show-build',str(file)], text=True)
            values = macos_minima(build)
            if not values:
                raise RuntimeError(f'Unable to determine macOS deployment target: {file.name}')
            count += 1
            maxima.extend((version_tuple(v), v, file.name) for v in values)
            output = subprocess.check_output(['otool','-L',str(file)], text=True)
            for line in output.splitlines()[1:]:
                dependency = line.strip().split(' (', 1)[0]
                if dependency.startswith(('/opt/homebrew/','/usr/local/','/Users/','/private/tmp/','/tmp/','/opt/local/')):
                    raise RuntimeError(f'Unbundled absolute dependency: {file.name}: {dependency}')
    if not count:
        raise RuntimeError('No Mach-O binaries found in application')
    _, minimum, source = max(maxima)
    return plist, info, declared, minimum, source, count

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('app', type=pathlib.Path)
    parser.add_argument('--stamp', action='store_true', help='Update LSMinimumSystemVersion before final code signing')
    args = parser.parse_args()
    plist, info, declared, minimum, source, count = inspect_bundle(args.app)
    if args.stamp and version_tuple(minimum) > version_tuple(declared):
        info['LSMinimumSystemVersion'] = minimum
        with plist.open('wb') as stream:
            plistlib.dump(info, stream, sort_keys=False)
    print(f'Mach-O files: {count}; declared macOS {declared}; required macOS {minimum} ({source})')
    print(f'NOWEN_MACOS_MINIMUM={minimum}')

if __name__ == '__main__':
    main()
