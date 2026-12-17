"""Build the AltStore Classic feed from the validated, unsigned device archive."""

import datetime
import hashlib
import json
import plistlib
import shutil
import sys
from pathlib import Path
from zipfile import ZipFile

APP = 'Payload/OpenCode.app/'
INFO = APP + 'Info.plist'
REPOSITORY = 'https://github.com/aivaxlabs/avi-mobile'
DOWNLOADS = REPOSITORY + '/releases/download/altstore'
ICON = 'https://github.com/aivaxlabs.png?size=512'


def package(archive, output, number):
    if number < 1:
        raise ValueError('Expected a positive workflow run number')
    with ZipFile(archive) as original:
        info = plistlib.loads(original.read(INFO))
        if (info['CFBundleIdentifier'] != 'ai.opencode.mobilecode'
                or info['CFBundleSupportedPlatforms'] != ['iPhoneOS']
                or APP + info['CFBundleExecutable'] not in original.namelist()):
            raise ValueError('Expected the unsigned OpenCode device build')
        if any(name.startswith((APP + '_CodeSignature/', APP + 'embedded.mobileprovision'))
               for name in original.namelist()):
            raise ValueError('Never repack a signed app')

        # 2026-12-17: Give Classic its own identity and update sequence, independent of App Store releases.
        info.update(
            CFBundleIdentifier='net.aivax.avi.mobile',
            CFBundleDisplayName='Avi Mobile',
            CFBundleShortVersionString=f'1.0.{number}',
            CFBundleVersion=str(number),
        )
        with ZipFile(output, 'x') as target:
            for item in original.infolist():
                # 2026-12-17: Shared groups for the extensions aren't available with personal signing.
                if not item.filename.startswith(APP) or item.filename.startswith(APP + 'PlugIns/'):
                    continue
                if item.filename == INFO:
                    target.writestr(item, plistlib.dumps(info, fmt=plistlib.FMT_BINARY))
                    continue
                with original.open(item) as source, target.open(item, 'w') as destination:
                    shutil.copyfileobj(source, destination)


def manifest(ipa):
    with ZipFile(ipa) as archive:
        if archive.testzip() or any(name.endswith('.appex/Info.plist') for name in archive.namelist()):
            raise ValueError('Invalid Classic archive')
        info = plistlib.loads(archive.read(INFO))
    privacy = {key: value for key, value in info.items() if 'UsageDescription' in key}
    if not all(privacy.get(key) for key in ('NSCameraUsageDescription', 'NSMicrophoneUsageDescription')):
        raise ValueError('Missing pairing or recording permission')
    with ipa.open('rb') as file:
        digest = hashlib.file_digest(file, 'sha256').hexdigest()
    version = {
        'version': info['CFBundleShortVersionString'],
        'buildVersion': info['CFBundleVersion'],
        'date': datetime.datetime.now(datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ'),
        'downloadURL': f'{DOWNLOADS}/{ipa.name}',
        'size': ipa.stat().st_size,
        'sha256': digest,
        'minOSVersion': info['MinimumOSVersion'],
    }
    app = {
        'name': info['CFBundleDisplayName'],
        'bundleIdentifier': info['CFBundleIdentifier'],
        'developerName': 'AIVAX Labs',
        'localizedDescription': 'Connect to Avi Desktop over your HTTPS tunnel. Choose Avi App and scan the pairing QR code. This preview omits widgets and app extensions.',
        'iconURL': ICON,
        'versions': [version],
        'appPermissions': {'entitlements': [], 'privacy': privacy},
    }
    return {
        'name': 'Avi Mobile',
        'identifier': 'net.aivax.avi.source',
        'sourceURL': f'{DOWNLOADS}/source.json',
        'website': REPOSITORY,
        'iconURL': ICON,
        'apps': [app],
        'news': [],
    }


if __name__ == '__main__':
    archive, number, attempt = sys.argv[1:]
    ipa = Path(f'Avi-{int(number)}-{int(attempt)}.ipa')
    package(archive, ipa, int(number))
    Path('source.json').write_text(json.dumps(manifest(ipa), indent=2) + '\n', encoding='utf-8')
