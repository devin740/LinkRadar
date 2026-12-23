// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Result, SectionStrip, parentOf } from "../src/Catalog";
import type { Filter, Item } from "../src/bridge";
afterEach(cleanup);
const base: Filter = {
  category: "video",
  version: "",
  tag: "",
  sort: "",
  page: 1,
  provider: "",
  check: "",
};
const props = {
  t: (s: string) => s,
  change: vi.fn(),
  clear: vi.fn(),
  options: [
    {
      kind: "category",
      value: "movie",
      parent: "video",
      label: "电影",
      count: 63,
    },
    {
      kind: "category",
      value: "documentary",
      parent: "video",
      label: "纪录片",
      count: 31,
    },
  ],
};
it("includes publisher archives and system media in Files", () => {
  for (const value of [
    "material",
    "dataset",
    "os-image",
    "source-archive",
    "binary-archive",
    "other",
    "uncategorized",
  ]) {
    expect(parentOf({ ...props.options[0], value, parent: "" })).toBe("files");
  }
  expect(
    parentOf({ ...props.options[0], value: "linux", parent: "software" }),
  ).toBe("software");
});
it("distinguishes online evidence and DHT metadata from a verified mirror", () => {
  const now = Date.parse("2026-12-20T01:00:00Z");
  const card = (patch: Partial<Item>) => (
    <Result
      v={{
        info: "软件", title: "Ubuntu 24.04", origin: "本轮复核",
        observed_at: new Date(now).toISOString(), ...patch,
      } as Item}
      clock={now}
      tab="searches"
      t={props.t}
      show={vi.fn()}
      bytes={() => ""}
      selected={false}
      change={props.change}
    />
  );
  const view = render(card({ check_state: "unchecked" }));
  expect(view.getByText(/本轮再次搜到 · 刚刚/)).toBeTruthy();
  expect(view.getByText("未检查")).toBeTruthy();
  view.rerender(card({ current: true, states: ["unsupported"] }));
  expect(view.getByText(/DHT 元数据已验证/)).toBeTruthy();
  expect(view.container.querySelector(".checkState")).toBeNull();
  view.rerender(card({ states: ["invalid", "needs_code"] }));
  expect(view.getByText("需要提取码")).toBeTruthy();
  view.rerender(card({
    check_state: "valid", states: ["invalid", "valid"],
    checked_at: new Date(now).toISOString(),
  }));
  expect(view.getByText("✓ 有效").title).toContain("2026");
});
it("uses live section totals without replacing sibling counts with a filtered subset", () => {
  const view = render(<SectionStrip {...props} filter={base} />);
  const selected = () =>
    view.container.querySelector("[aria-pressed=true] small")?.textContent;
  expect(selected()).toBe("94");
  view.rerender(<SectionStrip {...props} filter={base} visibleTotal={95} />);
  expect(selected()).toBe("95");
  for (const delta of [
    { provider: "quark" },
    { category: "movie" },
    { year: "2025" },
    { tag: "4K" },
    { language: "zh" },
    { days: 7 },
  ]) {
    view.rerender(
      <SectionStrip
        {...props}
        filter={{ ...base, ...delta }}
        visibleTotal={7}
      />,
    );
    expect(selected()).toBe("94");
  }
  view.rerender(<SectionStrip {...props} filter={base} visibleTotal={0} />);
  expect(selected()).toBe("0");
});
