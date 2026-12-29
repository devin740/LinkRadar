// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen, fireEvent } from "@testing-library/react";
import { Workbench } from "../src/Workbench";
import { api, type Control, type Session, type Page } from "../src/bridge";
vi.mock("../src/bridge", () => ({ api: { Workbench: vi.fn() } }));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  vi.restoreAllMocks();
});
function mount(route: string, controls: Control[]) {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  vi.mocked(api.Workbench).mockResolvedValue({ route, controls } as Page);
  render(
    <Workbench
      initial={route}
      epoch="first"
      instance={
        {
          local: true,
          instance_id: "local",
          permissions: ["workspace:manage"],
        } as Session
      }
      locale="zh-CN"
      t={(s) => s}
      close={() => {}}
      changed={() => {}}
      goNative={() => {}}
      goSaved={() => {}}
    />,
  );
}
it("submits fractional rule weights and preserves edits on a failed save", async () => {
  mount("/admin/categories?q=abc&page=3", [
    { role: "form", parent: -1, target: "/admin/categories", value: "apply" },
    {
      role: "input",
      name: "weight",
      style: "number",
      parent: 0,
      value: "0.5",
      min: "0.05",
      max: "2",
      step: "0.05",
    },
    { role: "submit", text: "提交规则", parent: 0 },
  ]);
  const input = (await screen.findByRole("spinbutton")) as HTMLInputElement;
  fireEvent.change(input, { target: { value: "0.65" } });
  expect(input.checkValidity()).toBe(true);
  vi.mocked(api.Workbench).mockResolvedValueOnce({
    status: "invalid",
    message: "无效规则",
  } as Awaited<ReturnType<typeof api.Workbench>>);
  fireEvent.click(screen.getByRole("button", { name: "提交规则" }));
  expect((await screen.findByRole("alert")).textContent).toContain("无效规则");
  expect(input.value).toBe("0.65");
  expect(input.isConnected).toBe(true);
});
it("keeps unsaved settings on in-page section jumps", async () => {
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  const scroll = vi.fn();
  HTMLElement.prototype.scrollIntoView = scroll;
  mount("/admin/collect", [
    { role: "form", parent: -1, target: "/admin/collect", value: "apply" },
    { role: "input", name: "name", style: "text", parent: 0 },
    { role: "link", target: "#sites", parent: -1 },
    { role: "text", parent: 2, text: "来源分区" },
    { role: "group", name: "sites", parent: -1 },
  ]);
  fireEvent.change(await screen.findByRole("textbox"), {
    target: { value: "draft" },
  });
  fireEvent.click(screen.getByRole("button", { name: "来源分区" }));
  expect(confirm).not.toHaveBeenCalled();
  expect(scroll).toHaveBeenCalled();
});
it("can pause live dashboard refresh", async () => {
  mount("/admin", [{ role: "heading", parent: -1 }]);
  const toggle = await screen.findByRole("checkbox", { name: "自动刷新" });
  expect((toggle as HTMLInputElement).checked).toBe(true);
  fireEvent.click(toggle);
  expect((toggle as HTMLInputElement).checked).toBe(false);
});

it("asks once before a filter replaces a second form with unsaved edits", async () => {
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
  mount("/admin/categories", [
    { role: "form", target: "/admin/categories", value: "apply", parent: -1 },
    { role: "input", name: "pattern", parent: 0 },
    { role: "form", target: "/admin/categories", parent: -1 },
    { role: "submit", text: "过滤", parent: 2 },
  ]);
  fireEvent.change(await screen.findByRole("textbox"), {
    target: { value: "draft" },
  });
  fireEvent.click(screen.getByRole("button", { name: "过滤" }));
  expect(confirm).toHaveBeenCalledTimes(1);
});

it("protects earlier group edits when saving the last group edited", async () => {
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  const route = "/admin/collect";
  mount(route, [
    { role: "form", target: route, value: "apply", parent: -1 },
    { role: "textarea", name: "seeds", parent: 0 },
    { role: "form", target: route, value: "apply", parent: -1 },
    { role: "input", name: "auto_sites", style: "number", value: "24", parent: 2 },
    { role: "submit", text: "保存自主爬虫设置", parent: 2 },
  ]);
  const seeds = await screen.findByRole("textbox");
  fireEvent.change(seeds, { target: { value: "https://example.org/" } });
  fireEvent.change(screen.getByRole("spinbutton"), { target: { value: "12" } });
  const save = screen.getByRole("button", { name: "保存自主爬虫设置" });
  fireEvent.click(save);
  expect(confirm).toHaveBeenCalledTimes(1);
  expect(api.Workbench).toHaveBeenCalledTimes(1);
  fireEvent.change(seeds, { target: { value: "" } });
  fireEvent.click(save);
  expect(confirm).toHaveBeenCalledTimes(1);
  expect(api.Workbench).toHaveBeenCalledTimes(2);
});
