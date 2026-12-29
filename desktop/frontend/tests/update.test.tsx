// @vitest-environment jsdom
import { expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useDesktopUpdates } from "../src/Updates";
import { api } from "../src/bridge";
vi.mock("../src/bridge", () => ({
  api: { UpdateStatus: vi.fn(), RestartForUpdate: vi.fn(), OpenLink: vi.fn() },
}));
function Shell() {
  const { prompt, about } = useDesktopUpdates((s) => s, true);
  return (
    <>
      {prompt}
      {about}
    </>
  );
}
it("leaves collection running until user chooses to restart and offers all legal links", async () => {
  const ready = {
    state: "ready",
    current: "0.17.0",
    version: "0.18.0",
    size: 10,
    received: 10,
    checked: 1,
  };
  vi.mocked(api.UpdateStatus).mockResolvedValue(ready);
  vi.mocked(api.OpenLink).mockResolvedValue(undefined);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Shell />
    </QueryClientProvider>,
  );
  fireEvent.click(await screen.findByRole("button", { name: "稍后" }, { timeout: 5000 }));
  expect(screen.queryByRole("complementary")).toBeNull();
  expect(api.RestartForUpdate).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "检查更新" }));
  await waitFor(() => expect(api.UpdateStatus).toHaveBeenCalledWith(true));
  fireEvent.click(screen.getByRole("button", { name: "官方网站" }));
  fireEvent.click(screen.getByRole("button", { name: "GitHub" }));
  expect(api.OpenLink).toHaveBeenCalledWith("https://linkradar.net");
  expect(api.OpenLink).toHaveBeenCalledWith(
    "https://github.com/devin740/LinkRadar",
  );
  await waitFor(() =>
    expect(
      screen
        .getByRole("button", { name: "重启完成更新" })
        .hasAttribute("disabled"),
    ).toBe(false),
  );
  fireEvent.click(screen.getByRole("button", { name: "重启完成更新" }));
  await waitFor(() => expect(api.RestartForUpdate).toHaveBeenCalledTimes(1));
});
