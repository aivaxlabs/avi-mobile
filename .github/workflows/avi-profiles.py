"""Prepare manual archive signing and local App Store export on a hosted Mac."""

import base64
import datetime
import os
import plistlib
import re
import subprocess
from pathlib import Path
from uuid import UUID


TARGETS = {
    'OpenCode': 'APP_PROFILE',
    'OpenCodeShare': 'SHARE_PROFILE',
    'OpenCodeNotifications': 'NOTIFICATIONS_PROFILE',
    'OpenCodeWidgets': 'WIDGETS_PROFILE',
}


def prepare_profiles():
    temporary = Path(os.environ['RUNNER_TEMP'])
    destination = Path.home() / 'Library/Developer/Xcode/UserData/Provisioning Profiles'
    destination.mkdir(parents=True, exist_ok=True)
    profiles = {}
    configuration = [
        'CODE_SIGN_STYLE = Manual',
        'CODE_SIGN_IDENTITY = Apple Distribution',
        'PROVISIONING_PROFILE_SPECIFIER = $(AVI_PROFILE_$(TARGET_NAME))',
    ]
    team = None
    app_id = None
    for target, variable in TARGETS.items():
        if not os.environ.get(variable):
            raise SystemExit(f'Missing {variable} for {target}')
        data = base64.b64decode(os.environ[variable], validate=True)
        decoded = subprocess.check_output(['security', 'cms', '-D'], input=data)
        profile = plistlib.loads(decoded)
        entitlements = profile['Entitlements']
        if 'ProvisionedDevices' in profile or profile.get('ProvisionsAllDevices') or entitlements.get('get-task-allow'):
            raise SystemExit(f'{target} requires an App Store Connect distribution profile')
        if profile['ExpirationDate'] <= datetime.datetime.now(datetime.timezone.utc).replace(tzinfo=None):
            raise SystemExit(f'Expired profile for {target}')

        prefix, bundle = entitlements['application-identifier'].split('.', 1)
        if target == 'OpenCode':
            team = profile['TeamIdentifier'][0]
            app_id = bundle
            if not re.fullmatch('[A-Z0-9]{10}', team) or '*' in bundle:
                raise SystemExit('An explicit App ID and Apple team are required')
            configuration.append(f'DEVELOPMENT_TEAM = {team}')
        suffix = target.removeprefix('OpenCode').lower()
        expected = f'{app_id}.{suffix}' if suffix else app_id
        if bundle != expected or prefix != team or profile['TeamIdentifier'] != [team]:
            raise SystemExit(f'Inconsistent team or bundle identifier for {target}')

        identifier = str(UUID(profile['UUID'])).upper()
        path = destination / f'{identifier}.mobileprovision'
        with path.open('xb') as installed:
            with (temporary / 'installed-profiles').open('a') as cleanup:
                print(path, file=cleanup)
            installed.write(data)
        profiles[bundle] = identifier
        configuration.append(f'AVI_PROFILE_{target} = {identifier}')

    export_options = {
        'method': 'app-store-connect',
        'destination': 'export',
        'teamID': team,
        'signingStyle': 'manual',
        'signingCertificate': 'Apple Distribution',
        'manageAppVersionAndBuildNumber': False,
        'provisioningProfiles': profiles,
    }
    (temporary / 'ExportOptions.plist').write_bytes(plistlib.dumps(export_options))
    (temporary / 'Signing.xcconfig').write_text('\n'.join(configuration) + '\n')


if __name__ == '__main__':
    prepare_profiles()
