from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


AUDIT_SCRIPT = Path(__file__).with_name('audit-cross-package-ports.sh')
USER_PORTS = '''DefaultListenPort = "8204"
DefaultDBPortDev = 8232
DefaultDBPortDocker = 8202
DefaultRedisPort = "8203"
DefaultPlatformPort = "8205"
DefaultChromiumCDPPort = "8206"
DefaultLLMPort = 8207
DefaultEmbeddingPort = 8208
DefaultRerankPort = 8209
'''
PLATFORM_PORTS = '''DefaultServerPort = "8205"
DefaultDBPortDev = 8212
DefaultRedisAddr = "localhost:8213"
DefaultOllamaBaseURL = "http://localhost:8207"
'''


class CrossPackagePortWorkspaceTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory(prefix='cross-package-ports-')
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.product = self.root / 'worktrees' / 'isolated product'
        self.workspace = self.root / 'actual workspace'
        self.script = self.product / 'scripts' / AUDIT_SCRIPT.name
        self.script.parent.mkdir(parents=True)
        shutil.copyfile(AUDIT_SCRIPT, self.script)
        self.write(self.product / 'user-server/internal/config/ports.go', USER_PORTS)
        self.write(self.product / 'user-server/config.yaml', 'base_url: http://127.0.0.1:8207\n')
        self.write(self.product / 'user-server/config/platform.yaml', 'base_url: http://127.0.0.1:8205\n')
        self.write(self.workspace / 'hivemtk-platform/platform-server/internal/config/ports.go', PLATFORM_PORTS)
        self.write(self.workspace / 'hivemtk-platform/platform-server/config.yaml', 'base_url: http://localhost:8207\n')
        self.bridge = self.workspace / 'hivemtk-bridge/src/core/constants.js'
        self.write(self.bridge, 'export const DEFAULT_USER_SERVER = { port: 8204 };\n')

    def write(self, path, content):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding='utf-8')

    def audit(self, *arguments):
        return subprocess.run(
            ['bash', str(self.script), *map(str, arguments)],
            cwd=self.root, capture_output=True, text=True, check=False,
        )

    def test_explicit_workspace_compares_peers_and_current_product(self):
        self.write(self.workspace / 'hivemtk-user/user-server/internal/config/ports.go', USER_PORTS.replace('8204', '9999'))
        result = self.audit('--workspace', self.workspace)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn('DefaultListenPort == bridge.DEFAULT_USER_SERVER.port (8204)', result.stdout)
        self.assertIn('DefaultPlatformPort == platform-server.DefaultServerPort (8205)', result.stdout)
        self.assertNotIn('Step 2/5 跨仓比对跳过', result.stdout)

    def test_default_workspace_preserves_adjacent_repository_layout(self):
        for repository in ('hivemtk-platform', 'hivemtk-bridge'):
            shutil.copytree(self.workspace / repository, self.product.parent / repository)
        result = self.audit()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn('DefaultListenPort == bridge.DEFAULT_USER_SERVER.port (8204)', result.stdout)
        self.assertIn('DefaultPlatformPort == platform-server.DefaultServerPort (8205)', result.stdout)

    def test_explicit_workspace_mismatch_is_rejected(self):
        self.write(self.bridge, 'export const DEFAULT_USER_SERVER = { port: 9999 };\n')
        result = self.audit('--workspace', self.workspace)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn('DefaultListenPort(8204) != bridge.DEFAULT_USER_SERVER.port(9999)', result.stdout)

    def test_explicit_workspace_missing_bridge_is_rejected(self):
        self.bridge.unlink()
        result = self.audit('--workspace', self.workspace)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn('constants.js', result.stdout + result.stderr)

    def test_explicit_workspace_missing_platform_is_rejected(self):
        (self.workspace / 'hivemtk-platform/platform-server/internal/config/ports.go').unlink()
        result = self.audit('--workspace', self.workspace)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_invalid_workspace_arguments_are_rejected_before_scanning(self):
        for arguments in [('--workspace',), ('--workspace', self.root / 'missing'), ('--unknown',)]:
            with self.subTest(arguments=arguments):
                result = self.audit(*arguments)
                self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
                self.assertNotIn('Step 1:', result.stdout)


if __name__ == '__main__':
    unittest.main()
