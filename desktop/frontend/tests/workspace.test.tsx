// @vitest-environment jsdom
import { StrictMode } from "react";
import { afterEach, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { translator, languages } from "../src/i18n";
import { Workspace } from "../src/Workspace";
import { api, type Session } from "../src/bridge";
vi.mock("../src/bridge", () => ({
  api: {
    SubmitSearch: vi.fn(),
    GetCapabilities: vi.fn(),
    List: vi.fn(),
    LoginEnabled: vi.fn(),
  },
}));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
function mount() {
  const session: Session = {
    instance_id: "test",
    version: "0.1",
    protocol: 1,
    permissions: ["catalog:read", "search:execute", "search:read"],
    local: false,
    generation: "a",
    paused: true,
    revision: "0",
    hot: ["LR-Fixture"],
  };
  vi.mocked(api.GetCapabilities).mockResolvedValue(session);
  const cache = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <StrictMode>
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
      </QueryClientProvider>
    </StrictMode>,
  );
}
it("never submits on mount, hover or IME confirmation", async () => {
  mount();
  const hot = screen.getByText("LR-Fixture");
  fireEvent.mouseEnter(hot);
  const field = screen.getByLabelText("输入关键词");
  fireEvent.change(field, { target: { value: "搜索" } });
  fireEvent.compositionStart(field);
  fireEvent.submit(field.closest("form")!);
  expect(api.SubmitSearch).not.toHaveBeenCalled();
  expect(screen.queryByText("任务")).toBeNull();
  fireEvent.compositionEnd(field);
  vi.mocked(api.SubmitSearch).mockRejectedValueOnce(Error("503 unavailable"));
  fireEvent.click(hot);
  fireEvent.click(hot);
  await waitFor(() =>
    expect(screen.getByRole("alert").textContent).toContain("503"),
  );
  expect(api.SubmitSearch).toHaveBeenCalledTimes(1);
});
it("keeps all 12 locales readable and resolves desktop language keys", () => {
  expect(Object.keys(languages)).toHaveLength(12);
  expect(translator("ja")("开始搜索")).toBe("検索を開始");
  for (const l of Object.keys(languages)) {
    expect(translator(l)("选择工作方式").length).toBeGreaterThan(0);
  }
});

it("localizes workbench commands and diagnostic feedback outside Chinese", () => {
  for (const k of [
    "工作台",
    "测试连接",
    "保存服务配置",
    "可选采集服务",
    "打开链接",
    "自动刷新",
    "收起筛选",
    "完整详情",
    "正在检测…",
    "未读",
    "请先选择资源",
    "未找到指定引擎",
  ]) {
    expect(translator("en")(k)).not.toBe(k);
    expect(translator("ja")(k)).not.toBe(k);
  }
  for (const lang of ["ko", "de", "pt-BR", "fr", "it", "ru", "es", "th"]) {
    expect(translator(lang)("工作台")).not.toBe("Workbench");
  }
});
