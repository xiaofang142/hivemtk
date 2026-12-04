import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


CHECKER = Path(__file__).resolve().with_name("check-build-budget.sh")


class BuildBudgetTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory(prefix="build-budget-", dir=os.environ.get("TMPDIR"))
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.environment = dict(os.environ, PATH=f"{self.root}:{os.environ['PATH']}", TMPDIR=str(self.root))
        self.write_executable("ps", '''#!/usr/bin/env python3
import json
import os
import sys
processes = json.loads(os.environ["BUDGET_TEST_PROCESSES"])
if "-p" in sys.argv:
    processes = [process for process in processes if str(process["pid"]) == sys.argv[sys.argv.index("-p") + 1]]
fields = sys.argv[sys.argv.index("-o") + 1] if "-o" in sys.argv else sys.argv[-1]
for process in processes:
    print(" ".join(str(process[field.rstrip("=")]) for field in fields.split(",")))
''')
        self.write_executable("vm_stat", '''#!/usr/bin/env python3
import os
print('Mach Virtual Memory Statistics: (page size of 4096 bytes)')
print('Pages free: ' + os.environ.get('BUDGET_TEST_FREE_PAGES', '262144') + '.')
print('Pages inactive: 0.')
print('Pages speculative: 0.')
''')
        self.write_executable("go", '''#!/usr/bin/env bash
printf 'EXECUTED %s\\n' "$*"
''')

    def write_executable(self, name, content):
        executable = self.root / name
        executable.write_text(content)
        executable.chmod(0o755)

    def check_budget(self, processes):
        self.environment["BUDGET_TEST_PROCESSES"] = json.dumps(processes)
        return subprocess.run(["bash", str(CHECKER), "go", "test", "./..."], env=self.environment,
                              text=True, capture_output=True, timeout=10)

    def go_driver(self, command="go run ./cmd/api"):
        return dict(pid=100, ppid=1, comm="/opt/go/bin/go", args=command, command=command)

    def running_service(self):
        executable = "/var/folders/session/go-build123/b001/exe/api"
        return dict(pid=200, ppid=100, comm="/var/folders/xw/", args=executable, command=executable)

    def assert_blocked(self, processes):
        result = self.check_budget(processes)
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertNotIn("EXECUTED", result.stdout)
        self.assertIn("BLOCK", result.stderr)

    def test_running_go_service_allows_heavy_test(self):
        result = self.check_budget([self.go_driver(), self.running_service()])
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("EXECUTED test -p 1 ./...", result.stdout)
        self.assertFalse((self.root / "hivemtk-go-heavy-slot").exists())

    def test_go_run_without_started_service_blocks(self):
        self.assert_blocked([self.go_driver()])

    def test_active_build_tools_alongside_running_service_block(self):
        for command in ("compile", "link", "vet", "service.test"):
            with self.subTest(command=command):
                process = dict(pid=300, ppid=100, comm=f"/go/tool/{command}", args=command, command=command)
                self.assert_blocked([self.go_driver(), self.running_service(), process])

    def test_other_go_commands_with_executable_child_block(self):
        for command in ("go test ./...", "go build ./...", "go vet ./..."):
            with self.subTest(command=command):
                self.assert_blocked([self.go_driver(command), self.running_service()])

    def test_unrelated_service_is_not_evidence_of_completed_go_run(self):
        service = self.running_service()
        service["ppid"] = 500
        self.assert_blocked([self.go_driver(), service])

    def test_non_go_executable_child_does_not_skip_driver(self):
        service = dict(pid=200, ppid=100, comm="/bin/sh", args="sh", command="sh")
        self.assert_blocked([self.go_driver(), service])

    def test_low_memory_still_blocks_running_service(self):
        self.environment["BUDGET_TEST_FREE_PAGES"] = "1"
        self.assert_blocked([self.go_driver(), self.running_service()])

    def test_active_heavy_slot_still_blocks_running_service(self):
        slot = self.root / "hivemtk-go-heavy-slot"
        slot.mkdir()
        (slot / "owner.pid").write_text(str(os.getpid()))
        self.assert_blocked([self.go_driver(), self.running_service()])
        self.assertEqual((slot / "owner.pid").read_text(), str(os.getpid()))


if __name__ == "__main__":
    unittest.main()
