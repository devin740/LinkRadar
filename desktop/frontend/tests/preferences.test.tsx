// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { usePlan } from "../src/SearchPlan";
afterEach(() => {
  cleanup();
  localStorage.clear();
});
it("keeps language but does not restore pre-consent online scopes", () => {
  localStorage.setItem(
    "search.preferences.demo",
    JSON.stringify({ scope: "hybrid", language: "ja" }),
  );
  const { result } = renderHook(() => usePlan("demo", false, "en", true, true));
  expect(result.current[0]).toMatchObject({ scope: "library", language: "ja" });
});
it("remembers a new online choice only on an enabled instance", () => {
  const first = renderHook(() => usePlan("demo"));
  act(() => first.result.current[1]({ scope: "online", language: "en" }));
  first.unmount();
  expect(renderHook(() => usePlan("demo")).result.current[0].scope).toBe(
    "online",
  );
  expect(
    renderHook(() => usePlan("demo", true, "", true, false)).result.current[0],
  ).toMatchObject({ scope: "library", language: "en" });
  expect(renderHook(() => usePlan("other")).result.current[0].scope).toBe(
    "library",
  );
});
