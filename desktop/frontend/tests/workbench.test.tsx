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
    {
      role: "input",
      name: "auto_sites",
      style: "number",
      value: "24",
      parent: 2,
    },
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

it("preserves changed sibling fields, without replaying stale revisions", async () => {
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  const route = "/admin/collect";
  const controls = (revision: string): Control[] => [
    { role: "form", target: route, value: "apply", parent: -1 },
    {
      role: "input",
      name: "section",
      style: "hidden",
      value: "crawler",
      parent: 0,
    },
    {
      role: "input",
      name: "revision",
      style: "hidden",
      value: revision,
      parent: 0,
    },
    { role: "textarea", name: "seeds", parent: 0 },
    { role: "input", name: "enabled", style: "checkbox", parent: 0 },
    { role: "form", target: route, value: "apply", parent: -1 },
    {
      role: "input",
      name: "section",
      style: "hidden",
      value: "automatic",
      parent: 5,
    },
    { role: "submit", text: "保存自主爬虫设置", parent: 5 },
  ];
  mount(route, controls("old"));
  fireEvent.change(await screen.findByRole("textbox"), {
    target: { value: "my edit" },
  });
  fireEvent.click(screen.getByRole("checkbox"));
  vi.mocked(api.Workbench).mockResolvedValueOnce({
    route,
    controls: controls("new"),
  } as Page);
  fireEvent.click(screen.getByText("保存自主爬虫设置"));
  await screen.findByText("操作已完成");
  expect(confirm).not.toHaveBeenCalled();
  expect((screen.getByRole("textbox") as HTMLTextAreaElement).value).toBe(
    "my edit",
  );
  expect((screen.getByRole("checkbox") as HTMLInputElement).checked).toBe(true);
  expect(
    document.querySelector<HTMLInputElement>('[name="revision"]')?.value,
  ).toBe("new");
  expect(document.querySelectorAll("form[data-pending]")).toHaveLength(1);
});

it("places seed search parameters before the navigation anchor", async () => {
  mount("/admin/sources", [
    { role: "form", target: "/admin/sources#seed-sites", parent: -1 },
    { role: "input", name: "seed_q", style: "text", parent: 0 },
    { role: "submit", text: "搜索种子", parent: 0 },
  ]);
  fireEvent.change(await screen.findByRole("textbox"), {
    target: { value: "test.org" },
  });
  fireEvent.click(screen.getByText("搜索种子"));
  expect(api.Workbench).toHaveBeenLastCalledWith(
    "first",
    "/admin/sources?seed_q=test.org#seed-sites",
    "zh-CN",
    false,
    [],
  );
});

it("finds settings in collapsed and adjacent panels, excluding control values", async () => {
  const page = (name: string, text: string): Control[] => [
    { parent: -1, role: "group", name, style: "panel" },
    { parent: 0, role: "details" },
    { parent: 1, role: "heading" },
    { parent: 2, role: "text", text },
    {
      parent: 1,
      role: "input",
      style: "hidden",
      name: "revision",
      value: "secret-value",
    },
  ];
  mount("/admin/settings", page("proxy", "配置代理"));
  const query = await screen.findByRole("searchbox");
  vi.mocked(api.Workbench).mockResolvedValueOnce({
    route: "/admin/collect",
    controls: page("automatic", "配置自主爬虫"),
  } as Page);
  fireEvent.change(query, { target: { value: "配置" } });
  await screen.findByRole("button", { name: /配置自主爬虫/ });
  fireEvent.change(query, { target: { value: "secret-value" } });
  expect(screen.getByText("没有匹配的设置")).toBeTruthy();
  fireEvent.change(query, { target: { value: "代理" } });
  fireEvent.keyDown(query, { key: "Enter" });
  expect(document.querySelector("details")?.open).toBe(true);
});
