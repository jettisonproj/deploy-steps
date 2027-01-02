import json
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest

TESTS_DIR = pathlib.Path(__file__).resolve().parent
SCRIPT = TESTS_DIR.parent / "add-preview-environment-tags.py"
INPUT_DIR = TESTS_DIR / "testdata" / "input"
EXPECTED_DIR = TESTS_DIR / "testdata" / "expected"


def read_files(path):
    return {p.name: p.read_text(encoding="utf-8") for p in path.iterdir()}


class EndToEndTest(unittest.TestCase):
    def setUp(self):
        temp_dir = tempfile.TemporaryDirectory(prefix="")
        self.addCleanup(temp_dir.cleanup)
        # The deploy step runs the script from the cloned repo, using a relative resource path
        self.repo_dir = pathlib.Path(temp_dir.name)
        self.resource_path = self.repo_dir / "pr"
        self.preview_url_file = self.repo_dir / "preview-url.txt"
        shutil.copytree(INPUT_DIR, self.resource_path)

    def run_script(self):
        return subprocess.run(
            [
                sys.executable,
                str(SCRIPT),
                "--repo-url", "https://github.com/jettisonproj/rollouts-demo-argo-configs.git",
                "--resource-path", "pr",
                "--pr-number", "12",
                "--revision", "0123456789abcdef0123456789abcdef01234567",
                "--workflow-url", "https://argo.osoriano.com/workflows/jettisonproj/github-pr-abcde",
                "--preview-url-protocol", "https",
                "--preview-url-file", str(self.preview_url_file),
            ],
            cwd=self.repo_dir,
            capture_output=True,
            text=True,
        )

    def test_update(self):
        result = self.run_script()
        self.assertEqual(result.returncode, 0, result.stderr)

        actual = read_files(self.resource_path)
        expected = read_files(EXPECTED_DIR)
        self.assertEqual(actual.keys(), expected.keys())
        for name in expected:
            with self.subTest(name):
                self.assertEqual(json.loads(actual[name]), json.loads(expected[name]))

        self.assertEqual(
            self.preview_url_file.read_text(encoding="utf-8"),
            "https://rollouts-demo-pr-12-0123456.osoriano.com\n",
        )

    def test_invalid_manifest(self):
        # This is the last file, so the other files are processed before it
        (self.resource_path / "z-route.yaml").write_text(
            "{kind: HTTPRoute, metadata: {name: z}, spec: {hostnames: [other.osoriano.com]}}"
        )
        before = read_files(self.resource_path)

        result = self.run_script()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("z-route.yaml: expected HTTPRoute hostname rollouts-demo-pr.osoriano.com", result.stderr)
        self.assertEqual(read_files(self.resource_path), before)
        self.assertFalse(self.preview_url_file.exists())


if __name__ == "__main__":
    unittest.main()
