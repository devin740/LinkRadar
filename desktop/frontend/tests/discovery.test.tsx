// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { translator } from "../src/i18n";
import { Workspace } from "../src/Workspace";
import { api, type Session, type Page, type Installer } from "../src/bridge";
import { matchesHost, packageLabel, packagesFor } from "../src/installers";
import { plainKeyword } from "../src/Discovery";
import { flathubPage, resourceAction } from "../src/ResourceView";
import { shortcut, useBookmarks } from "../src/Bookmarks";
import { act, renderHook } from "@testing-library/react";

vi.mock("../src/bridge", () => ({
  clientHardware: () => ({ os: "macOS", arch: "arm64" }),
  api: {
    SubmitSearch: vi.fn(),
    GetCapabilities: vi.fn(),
    List: vi.fn(),
    Manage: vi.fn(),
    GetResource: vi.fn(),
    UpdateStatus: vi.fn().mockResolvedValue({ state: "disabled" }),
    LoginEnabled: vi.fn(),
  },
}));
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  localStorage.clear();
});

const mac = { os: "macOS", arch: "arm64" };
const intel = { os: "macOS", arch: "amd64" };
const asset = (arch: string, os = "macOS") =>
  ({
    arch,
    os,
    name: "OBS-" + arch + ".dmg",
    size: "10000000",
    url: "https://example.org/" + arch,
  }) as Installer;
const packages = [
  asset("x64"),
  asset("Universal"),
  asset("ARM64"),
  asset("x64", "Windows"),
];
it("prefers the host architecture and keeps manual downloads for other systems", () => {
  const arm = packagesFor(packages, "macOS", mac);
  expect(arm.map((x) => x.arch)).toEqual(["ARM64", "Universal", "x64"]);
  expect(packageLabel(arm[0])).toContain("Apple Silicon");
  expect(packageLabel(packagesFor(packages, "macOS", intel)[0])).toContain(
    "Intel",
  );
  expect(matchesHost(arm[2], mac)).toBe(false);
  expect(matchesHost(arm[1], intel)).toBe(true);
  expect(matchesHost(arm[0], { os: "macOS", arch: "" })).toBe(false);
  expect(packagesFor(packages, "Windows", mac)).toEqual([packages[3]]);
  expect(packages[0].arch).toBe("x64");
});
it("never suggests or saves links, tokens or exact hashes", () => {
  for (const s of [
    "https://example.org",
    "magnet:?xt=urn:btih:test",
    "提取码 ABCD",
    "TOKEN value",
    "1".repeat(40),
    "a".repeat(61),
  ]) {
    expect(plainKeyword(s)).toBe(false);
  }
  expect(plainKeyword("OBS Studio")).toBe(true);
});
it("keeps bookmarks scoped to the selected instance and history in memory", () => {
  const warn = vi.fn();
  const first = renderHook(() => useBookmarks("first", warn));
  act(() => first.result.current.remember("999"));
  act(() => first.result.current.toggleId("42"));
  const entry = shortcut("machine learning", {
    category: "paper",
    language: "zh",
    page: 4,
    version: "123",
  })!;
  expect(entry.criteria).toEqual({ category: "paper", language: "zh" });
  expect(shortcut("machine learning", { engine: "external" })).toBeUndefined();
  expect(shortcut("machine learning", { tag: "password" })).toBeUndefined();
  act(() => first.result.current.toggleShortcut(entry));
  expect(first.result.current.history).toEqual(["999"]);
  expect(warn).not.toHaveBeenCalled();
  first.unmount();
  const restored = renderHook(() => useBookmarks("first", warn));
  expect(restored.result.current.history).toEqual([]);
  expect(restored.result.current.ids).toEqual(["42"]);
  expect(restored.result.current.shortcuts).toEqual([entry]);
  const other = renderHook(() => useBookmarks("second", warn));
  expect(other.result.current.ids).toEqual([]);
  expect(other.result.current.shortcuts).toEqual([]);
  act(() => restored.result.current.toggleId("42"));
  act(() => restored.result.current.toggleShortcut(entry));
  expect(restored.result.current.ids).toEqual([]);
  expect(restored.result.current.shortcuts).toEqual([]);
});
it("separates the Flathub installation page from a direct Flatpak reference", () => {
  const ref = "https://dl.flathub.org/repo/appstream/org.blender.Blender.flatpakref";
  expect(flathubPage("direct", ref)).toBe("https://flathub.org/apps/org.blender.Blender");
  expect(flathubPage("baidu", ref)).toBe("");
  expect(flathubPage("direct", ref.replace(".org/", ".org.invalid/"))).toBe("");
  expect(flathubPage("direct", ref + "?version=1")).toBe("");
});
it("chooses actions by protocol, provider and actual resource type", () => {
  expect(
    resourceAction("software", "direct", "https://flathub.org/apps/blender"),
  ).toBe("查看安装方式");
  expect(resourceAction("paper", "doi", "https://doi.org/10.1234/abc")).toBe(
    "查看论文",
  );
  expect(resourceAction("paper", "magnet", "magnet:?x")).toBe("复制磁力链接");
  expect(resourceAction("course", "baidu", "https://pan.baidu.com/x")).toBe(
    "打开分享页",
  );
});

const obs = {
  repo: "obsproject/obs-studio",
  name: "OBS Studio",
  version: "1.2.3",
  label: "影音",
  stars: 42,
  packages,
  description: "Streaming",
  tags: [],
};
function mount(empty = true, admin = true) {
  const session: Session = {
    instance_id: "example",
    generation: "e",
    version: "0.15.0",
    protocol: 1,
    local: true,
    revision: "1",
    paused: true,
    indexed_search: true,
    hybrid_default: !empty,
    app_store: true,
    hot: [],
    permissions: [
      "catalog:read",
      "search:execute",
      "search:read",
      ...(admin
        ? [
            "operations:read",
            "sources:manage",
            "collection:manage",
            "preferences:manage",
          ]
        : []),
    ],
  };
  vi.mocked(api.GetCapabilities).mockResolvedValue(session);
  vi.mocked(api.Manage).mockResolvedValue({ status: "ok" } as Page);
  vi.mocked(api.SubmitSearch).mockResolvedValue({
    search_id: "a",
    scope: "local_disabled",
  } as Page);
  vi.mocked(api.List).mockImplementation(async (_, section, id, f) => {
    const data = {
      page: 1,
      pages: 1,
      scope: "local_disabled",
      status: "completed",
      visible_total: 0,
      items: [],
      options: [],
    };
    const result = (value: unknown) =>
      ({ ...data, ...(value as object) }) as Page;
    switch (section) {
      case "activity":
        return result({
          status: "paused",
          activity: { paused: true, enabled: 2 },
        });
      case "overview":
        return result({
          items: [
            { id: "catalog", count: empty ? 0 : 42 },
            { id: "apps", count: 80 },
          ],
        });
      case "preferences":
        return result({
          items: [{ id: "online_search_enabled", enabled: !empty }],
        });
      case "origins":
        return result({ inventory: { available: 0, adapters: 2 } });
      case "apps":
        return result({ visible_total: 1, apps: [obs] });
      case "sites":
        return result({ visible_total: f.provider ? 24 : 40 });
      case "code":
        return result({ visible_total: f.provider ? 3 : 40 });
      case "facets":
        return id === "code"
          ? result({
              options: [
                {
                  kind: "category",
                  value: "ai",
                  label: "AI 与大模型",
                  count: 42,
                },
              ],
            })
          : result({});
      case "searches":
        return result({ visible_total: !empty && !f.category ? 42 : 0 });
      default:
        return result({});
    }
  });
  const cache = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={cache}>
      <Workspace
        session={session}
        t={translator("zh-CN")}
        leave={vi.fn()}
        lang="zh-CN"
        theme="dark"
        language={vi.fn()}
        appearance={vi.fn()}
      />
    </QueryClientProvider>,
  );
}
function submit(input: HTMLElement, query: string) {
  fireEvent.change(input, { target: { value: query } });
  fireEvent.submit(input.closest("form")!);
}
const nav = () => within(screen.getByRole("navigation"));
it("shows a store match even when a paused library has no resources and opens the native installer", async () => {
  mount();
  expect(await screen.findByText("本地资源库为空")).toBeTruthy();
  expect(screen.queryByText("采集动态")).toBeNull();
  expect(
    screen
      .getByRole("option", { name: "联网搜索 · 不可用" })
      .hasAttribute("disabled"),
  ).toBe(true);
  expect(document.querySelectorAll("nav [data-group] small")).toHaveLength(0);
  submit(screen.getByLabelText("输入关键词"), "OBS Studio");
  fireEvent.click(await screen.findByText("OBS Studio"));
  expect(
    (await screen.findByText("适合本机")).closest(".packageAsset")?.textContent,
  ).toContain("ARM64");
  fireEvent.click(screen.getByText("返回软件库"));
  expect(
    screen.getByLabelText<HTMLInputElement>("搜索应用、用途或替代品").value,
  ).toBe("OBS Studio");
  expect(
    (await screen.findByText("OBS Studio"))
      .closest(".release")
      ?.querySelectorAll(".releaseOptions button"),
  ).toHaveLength(2);
  fireEvent.click(screen.getByText("软件资源"));
  await waitFor(() =>
    expect(
      vi
        .mocked(api.List)
        .mock.calls.some(
          ([, k, id, f]) =>
            k === "searches" && id === "a" && f.category === "software",
        ),
    ).toBe(true),
  );
  expect(api.SubmitSearch).toHaveBeenCalledTimes(1);
  expect(screen.getByLabelText<HTMLInputElement>("输入关键词").value).toBe(
    "OBS Studio",
  );
  expect(nav().getByLabelText("首页").hasAttribute("aria-current")).toBe(false);
  expect(nav().getByLabelText("搜索结果").getAttribute("aria-current")).toBe(
    "page",
  );
  fireEvent.click(await screen.findByText("配置联网搜索"));
  expect(await screen.findByText("启用联网搜索")).toBeTruthy();
});
it("starts collection only on explicit action and hides configuration for read-only sessions", async () => {
  mount();
  fireEvent.click(await screen.findByText("开始采集"));
  expect(api.Manage).toHaveBeenCalledWith(
    "e",
    "collection",
    expect.objectContaining({ enabled: true }),
  );
  cleanup();
  mount(true, false);
  expect(await screen.findByText("本地资源库为空")).toBeTruthy();
  expect(screen.queryByText("开始采集")).toBeNull();
  expect(screen.queryByText("配置联网搜索")).toBeNull();
});
it("clears code filters on global search and reuses the original search across directories", async () => {
  mount(false);
  fireEvent.click(nav().getByLabelText("代码"));
  fireEvent.click(await screen.findByText("AI 与大模型"));
  await waitFor(() =>
    expect(
      vi
        .mocked(api.List)
        .mock.calls.some(([, k, , f]) => k === "code" && f.category === "ai"),
    ).toBe(true),
  );
  submit(screen.getByLabelText("搜索资源…"), "Blender");
  await screen.findByText("42 条结果");
  expect(api.SubmitSearch).toHaveBeenCalledWith(
    "e",
    expect.any(String),
    "Blender",
    "hybrid",
    expect.objectContaining({ provider: "", category: "", tag: "" }),
  );
  const tabs = () => within(screen.getByRole("group", { name: "搜索结果" }));
  fireEvent.click(tabs().getByText("网站"));
  expect(screen.getByLabelText<HTMLInputElement>("筛选名称").value).toBe(
    "Blender",
  );
  fireEvent.click(tabs().getByText("代码"));
  expect(screen.getByLabelText<HTMLInputElement>("筛选名称").value).toBe(
    "Blender",
  );
  fireEvent.click(tabs().getByText("全部资源"));
  await screen.findByText("42 条结果");
  expect(api.SubmitSearch).toHaveBeenCalledTimes(1);
  expect(
    vi
      .mocked(api.List)
      .mock.calls.filter(([, k]) => k === "searches")
      .every(([, , , f]) => !f.category),
  ).toBe(true);
});
it("removes the active resource category on a new search and offers the actual total for an empty section", async () => {
  mount(false);
  submit(screen.getByLabelText("输入关键词"), "Blender");
  await screen.findByText("42 条结果");
  const software = () =>
    within(document.querySelector(".sectionStrip")! as HTMLElement).getByText(
      "软件",
    );
  fireEvent.click(software());
  fireEvent.click(await screen.findByText(/查看全部结果.*42/));
  await screen.findByText("42 条结果");
  fireEvent.click(software());
  await screen.findByText("0 条结果");
  submit(screen.getByLabelText("输入关键词"), "机器学习");
  await screen.findByText("42 条结果");
  expect(api.SubmitSearch).toHaveBeenCalledTimes(2);
  expect(
    vi
      .mocked(api.List)
      .mock.calls.filter(([, k]) => k === "searches")
      .at(-1)?.[3].category,
  ).toBe("");
});
it("keeps a failed online query visible and provides a local retry", async () => {
  mount(false, false);
  vi.mocked(api.SubmitSearch).mockRejectedValueOnce(Error("503 unavailable"));
  submit(screen.getByLabelText("输入关键词"), "Blender");
  expect((await screen.findByRole("alert")).textContent).toContain("503");
  expect(screen.getByLabelText<HTMLInputElement>("输入关键词").value).toBe(
    "Blender",
  );
  fireEvent.click(await screen.findByText("搜索收录库"));
  await screen.findByText("42 条结果");
  expect(api.SubmitSearch).toHaveBeenLastCalledWith(
    "e",
    expect.any(String),
    "Blender",
    "library",
    expect.anything(),
  );
});
