// @vitest-environment jsdom
import { it, expect, vi } from "vitest";
import { render, fireEvent } from "@testing-library/react";
import { Pager, pageNumbers, pageSize, pageSizes } from "../src/Pager";
it("keeps pages contiguous with first and last anchors", () => {
  expect(pageNumbers(1, 3)).toEqual([1, 2, 3]);
  expect(pageNumbers(6, 20)).toEqual([1, 0, 4, 5, 6, 7, 8, 0, 20]);
  expect(pageNumbers(19, 20)).toEqual([1, 0, 16, 17, 18, 19, 20]);
});
it("uses multiples of four and migrates old sizes", () => {
  expect(pageSizes.every((n) => n % 4 === 0)).toBe(true);
  localStorage.setItem("catalog.size", "30");
  expect(pageSize()).toEqual(32);
  localStorage.setItem("catalog.size", "50");
  expect(pageSize()).toEqual(48);
  localStorage.clear();
});
it("rejects invalid jumps and goes to a valid page", () => {
  const next = vi.fn(),
    resize = vi.fn();
  const p = render(
    <Pager
      t={(s) => s}
      size={24}
      page={4}
      pages={50}
      next={next}
      resize={resize}
      showSize
    />,
  );
  const input = p.getByLabelText("跳转页码");
  for (const value of ["-1", "0", "1.2", "51", "10"]) {
    fireEvent.change(input, { target: { value } });
    fireEvent.submit(input.closest("form")!);
  }
  expect(next.mock.calls).toEqual([[10]]);
  fireEvent.change(p.getByLabelText("每页"), { target: { value: "48" } });
  expect(resize).toHaveBeenCalledWith(48);
});
