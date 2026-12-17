import hashlib
import plistlib
import tempfile
import unittest
from pathlib import Path
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED

from source import APP, INFO, manifest, package


class SourceTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.original = Path(directory.name) / 'avi-unsigned.ipa'
        self.output = Path(directory.name) / 'Avi-12-1.ipa'
        self.info = {
            'CFBundleIdentifier': 'ai.opencode.mobilecode',
            'CFBundleSupportedPlatforms': ['iPhoneOS'],
            'CFBundleExecutable': 'OpenCode',
            'MinimumOSVersion': '26.0',
            'NSCameraUsageDescription': 'Pair via QR',
            'NSMicrophoneUsageDescription': 'Send voice',
            'NSLocalNetworkUsageDescription': 'Connect to desktop',
        }
        with ZipFile(self.original, 'w', ZIP_DEFLATED) as archive:
            archive.writestr(INFO, plistlib.dumps(self.info))
            executable = ZipInfo(APP + 'OpenCode')
            executable.external_attr = 0o100755 << 16
            archive.writestr(executable, b'fixture')
            archive.writestr(APP + 'PlugIns/Share.appex/Info.plist', b'extension')
            archive.writestr(APP + 'Frameworks/Library', b'framework')

    def test_feed_matches_final_archive(self):
        package(self.original, self.output, 12)
        app = manifest(self.output)['apps'][0]
        with ZipFile(self.output) as archive:
            info = plistlib.loads(archive.read(INFO))
            self.assertFalse(any('PlugIns/' in path for path in archive.namelist()))
            self.assertEqual(archive.read(APP + 'Frameworks/Library'), b'framework')
            self.assertEqual(archive.getinfo(APP + 'OpenCode').external_attr >> 16, 0o100755)
        self.assertEqual(app['bundleIdentifier'], info['CFBundleIdentifier'])
        self.assertNotEqual(app['bundleIdentifier'], self.info['CFBundleIdentifier'])
        self.assertEqual(app['appPermissions']['privacy']['NSLocalNetworkUsageDescription'], 'Connect to desktop')
        version = app['versions'][0]
        self.assertEqual(version['version'], '1.0.12')
        self.assertEqual(version['buildVersion'], info['CFBundleVersion'])
        self.assertEqual(version['size'], self.output.stat().st_size)
        self.assertEqual(version['sha256'], hashlib.sha256(self.output.read_bytes()).hexdigest())
        self.assertTrue(version['downloadURL'].endswith('/altstore/Avi-12-1.ipa'))

    def test_excludes_provisioned_artifacts(self):
        with ZipFile(self.original, 'a') as archive:
            archive.writestr(APP + 'embedded.mobileprovision', b'profile')
        with self.assertRaisesRegex(ValueError, 'signed app'):
            package(self.original, self.output, 12)
        self.assertFalse(self.output.exists())
