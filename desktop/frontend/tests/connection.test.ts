// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import { remembered, remember, restore } from "../src/connection";
import { api, type Session } from "../src/bridge";
vi.mock("../src/bridge", () => ({
  api: { StartLocal: vi.fn(), ConnectServer: vi.fn() },
}));
afterEach(() => {
  localStorage.clear();
  vi.clearAllMocks();
});
it("resumes local mode with collection disabled", () => {
  expect(remembered()).toBeUndefined();
  remember({ local: true } as Session, "", false);
  restore(remembered()!);
  expect(api.StartLocal).toHaveBeenCalledWith(false);
});
it("pairs by instance identity without storing a secret", () => {
  remember(
    {
      local: false,
      instance_id: "demo",
      token: "secret",
    } as unknown as Session,
    "https://example.org",
    true,
  );
  expect(localStorage.getItem(localStorage.key(0)!)).not.toContain("secret");
  restore(remembered()!);
  expect(api.ConnectServer).toHaveBeenCalledWith(
    "https://example.org",
    "demo",
    "",
  );
});
it("does not auto-connect to malformed preferences", () => {
  for (const address of [
    "http://example.org",
    "https://user@example.org",
    "https://example.org?a=1",
    "invalid",
  ]) {
    localStorage.setItem(
      "linkradar.connection.v1",
      JSON.stringify({ local: false, address, id: "demo" }),
    );
    expect(remembered()).toBeUndefined();
  }
});
