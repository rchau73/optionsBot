import "@testing-library/jest-dom";
import { configure } from "@testing-library/react";

// findBy*/waitFor give up after 1 s by default. On a loaded runner (Go -race beside
// every jest worker, the same cause as testTimeout in jest.config.mjs) the first
// render of a file took longer and a passing test failed (#1006: notifications.test.jsx,
// 100 ms alone). A real missing element still fails, after 5 s.
configure({ asyncUtilTimeout: 5_000 });
