"""agent_result.py: every RESULT form a finished run printed (#1088)."""
import os
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(__file__))
import agent_result  # noqa: E402


class ParseTest(unittest.TestCase):
    def test_the_forms_runs_printed(self):
        cases = {
            "summary\nRESULT: done\n": "done",
            "RESULT: DONE\n": "done",  # #935
            "RESULT: DONE — branch agent/issue-969, commit 13e3d51\n": "done",  # #969
            "RESULT: success — branch agent/issue-962, 1 commit\n": "done",  # #962, #976, #977
            "RESULT: done — branch `agent/issue-1071`, not pushed.\n": "done",  # #1071
            "```\nRESULT\nstatus: done\nissue: 1008\n```\n": "done",  # #1008
            "**RESULT: done**\n": "done",
            "RESULT: needs_human\n": "needs_human",
            "RESULT: needs-person — the price needs counsel\n": "needs_human",  # #861
            "RESULT: blocked — no data\n": "needs_human",  # #887
        }
        for text, want in cases.items():
            with self.subTest(text=text):
                self.assertEqual(agent_result.parse(text), want)

    def test_no_result_is_not_finished(self):
        for text in ("I wrote the brief and committed it.\n", "", "RESULTS of the tests: all pass\n",
                     "RESULT: maybe\n", "RESULT\nissue: 12\n"):
            with self.subTest(text=text):
                self.assertEqual(agent_result.parse(text), "")

    def test_the_first_result_wins(self):
        self.assertEqual(agent_result.parse("RESULT: needs_human\n...\nRESULT: done\n"), "needs_human")

    def test_cli_prints_the_word(self):
        with tempfile.NamedTemporaryFile("w", suffix=".md", delete=False) as f:
            f.write("done.\nRESULT: Success\n")
        try:
            out = subprocess.run([sys.executable, os.path.join(os.path.dirname(__file__), "agent_result.py"), f.name],
                                 capture_output=True, text=True, check=True).stdout
        finally:
            os.unlink(f.name)
        self.assertEqual(out.strip(), "done")


if __name__ == "__main__":
    unittest.main()
