import hashlib
import json
import tempfile
import unittest
import zipfile
from pathlib import Path

from package_integrated import build

class IntegratedPackageTests(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp(prefix='rf4-integrated-test-'))
        self.hub = self.tmp / 'hub.zip'
        with zipfile.ZipFile(self.hub, 'w') as z:
            z.writestr('RF4-Hub/RF4Hub.exe', b'hub')
            z.writestr('RF4-Hub/compatibility/bin/launcher.exe', b'launcher')
        self.server = self.tmp / 'rf4_server_simulator-v1.0.0-windows-amd64.zip'
        with zipfile.ZipFile(self.server, 'w') as z: z.writestr('rf4_server_simulator-v1.0.0/bin/seed.exe', b'seed')
        self.ofcm = self.tmp / 'ofcm'
        self.ofcm.mkdir()
        client = self.ofcm / 'OFCM-Client-win-x64.zip'
        with zipfile.ZipFile(client, 'w') as z:
            z.writestr('ofcm-package.json', json.dumps({'schema':1,'target':'Client','apiVersion':'0.9.0','gameVersion':'4.0.25034'}))
        interop = self.ofcm / 'ofcm-interop-win-x64-4.0.25034.zip'
        with zipfile.ZipFile(interop, 'w') as z: z.writestr('BepInEx/interop/Assembly-CSharp.dll', b'assembly')
        for name in ('OFCM-Server-win-x64.zip', 'OFCM-ServerOverlay.zip'): (self.ofcm / name).write_bytes(b'asset')
        (self.ofcm / 'ofcm-compatibility.json').write_text(json.dumps({'schema':1,'gameVersion':'4.0.25034'}), encoding='utf-8')
        assets = {}
        for name in ('OFCM-Client-win-x64.zip','OFCM-Server-win-x64.zip','OFCM-ServerOverlay.zip','ofcm-compatibility.json','ofcm-interop-win-x64-4.0.25034.zip'):
            data=(self.ofcm/name).read_bytes(); assets[name]={'name':name,'size':len(data),'digest':'sha256:'+hashlib.sha256(data).hexdigest()}
        (self.ofcm/'ofcm-release.json').write_text(json.dumps({'release_tag':'preview-test','assets':assets}), encoding='utf-8')

    def test_pure_and_mod_layouts(self):
        pure = build('hub','v1.0.0','4.0.25034','stable',self.hub,self.server,self.tmp)
        self.assertTrue(pure.is_file())
        mod = build('hub-mod','v1.0.0','4.0.25034','stable',self.hub,self.server,self.tmp,self.ofcm)
        with zipfile.ZipFile(mod) as z:
            names=set(z.namelist())
            self.assertIn('RF4-Hub/components/client-4.0.25034-0.9.0.zip', names)
            self.assertIn('RF4-Hub/components/interop-4.0.25034/Assembly-CSharp.dll', names)
            manifest=json.loads(z.read('RF4-Hub/rf4ss-distribution.json'))
            self.assertEqual(manifest['flavor'],'hub-mod')
            self.assertEqual(manifest['serverTag'],'v1.0.0')
            self.assertEqual(manifest['ofcm']['releaseTag'],'preview-test')

if __name__ == '__main__': unittest.main()
