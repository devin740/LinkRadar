// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { translator } from "../src/i18n";
import { needsGuide, SourceSetup } from "../src/SourceSetup";
import { api, type Session } from "../src/bridge";

vi.mock("../src/bridge", () => ({
  api: { LocalAccess: vi.fn(), StartLocal: vi.fn() },
}));
const session = {
  local: true,
  paused: true,
  independent_sources: true,
  instance_id: "a",
  generation: "g",
} as Session;
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  localStorage.clear();
});
async function mount() {
  const finish = vi.fn(),
    disconnected = vi.fn();
  vi.mocked(api.LocalAccess).mockResolvedValueOnce({
    items: [{ id: "dht", enabled: false, current: false }],
  } as never);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SourceSetup
        session={session}
        finish={finish}
        disconnected={disconnected}
        t={translator("zh-CN")}
      />
    </QueryClientProvider>,
  );
  const toggle = screen.getByRole("switch") as HTMLInputElement;
  await waitFor(() => expect(toggle.disabled).toBe(false));
  expect(toggle.checked).toBe(false);
  return {
    finish,
    disconnected,
    toggle,
    submit: () => fireEvent.click(screen.getByRole("button", { name: "完成" })),
  };
}
it.each([
  ["网站采集", "crawler"],
  ["联网搜索", "engines"],
])("opens %s without enabling network features", async (label, target) => {
  const { finish, submit } = await mount();
  expect(needsGuide(session)).toBe(true);
  expect(needsGuide({ ...session, local: false })).toBe(false);
  fireEvent.click(screen.getByText(label));
  submit();
  await waitFor(() => expect(finish).toHaveBeenCalledWith(session, target));
  expect(api.LocalAccess).toHaveBeenCalledTimes(1);
  expect(api.StartLocal).not.toHaveBeenCalled();
  expect(needsGuide(session)).toBe(false);
  expect(needsGuide({ ...session, instance_id: "b" })).toBe(true);
});
it("changes DHT only on confirmation and retains pause when restarting", async () => {
  const { finish, submit, toggle } = await mount();
  fireEvent.click(toggle);
  expect(api.LocalAccess).toHaveBeenCalledTimes(1);
  vi.mocked(api.LocalAccess).mockResolvedValueOnce({
    items: [{ id: "dht", enabled: true, current: false }],
  } as never);
  const next = { ...session, generation: "next" };
  vi.mocked(api.StartLocal).mockResolvedValueOnce(next);
  submit();
  await waitFor(() => expect(finish).toHaveBeenCalledWith(next, undefined));
  expect(api.LocalAccess).toHaveBeenLastCalledWith("g", "dht-on", []);
  expect(api.StartLocal).toHaveBeenCalledWith(false);
});
it("keeps guide available on failed consent", async () => {
  const { finish, submit, toggle } = await mount();
  fireEvent.click(toggle);
  vi.mocked(api.LocalAccess).mockRejectedValueOnce(new Error("write failed"));
  submit();
  expect((await screen.findByRole("alert")).textContent).toBe("write failed");
  expect(finish).not.toHaveBeenCalled();
  expect(api.StartLocal).not.toHaveBeenCalled();
  expect(needsGuide(session)).toBe(true);
});
