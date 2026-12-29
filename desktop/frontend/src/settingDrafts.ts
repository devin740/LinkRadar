// Section saves render a fresh set of controls. Keep only changed, editable
// sibling fields in memory. The server owns all revisions and hidden fields.
type Input = HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement;
type Value = string | boolean;
export type Drafts = Map<string, Map<string, Value>>;

function groupKey(form: HTMLFormElement) {
  const section = form.querySelector<HTMLInputElement>(
    'input[type="hidden"][name="section"]',
  )?.value;
  if (!section || section === "reset") return "";
  return form.dataset.target + "#" + section;
}
function fields(form: HTMLFormElement) {
  const result = new Map<string, Input>();
  for (const node of Array.from(form.elements)) {
    if (
      !(
        node instanceof HTMLInputElement ||
        node instanceof HTMLTextAreaElement ||
        node instanceof HTMLSelectElement
      ) ||
      node.disabled ||
      !node.name ||
      node.type === "hidden"
    )
      continue;
    const key = [
      node.name,
      node.type,
      ["radio", "checkbox"].includes(node.type) ? node.value : "",
    ].join(":");
    if (result.has(key)) return;
    result.set(key, node);
  }
  return result;
}

export function captureDrafts(
  edited: Set<HTMLFormElement>,
  saving: HTMLFormElement,
) {
  const drafts: Drafts = new Map();
  if (!groupKey(saving)) return;
  for (const form of edited) {
    if (form === saving) continue;
    const key = groupKey(form);
    const inputs = fields(form);
    if (!key || !inputs || drafts.has(key)) return;
    const values = new Map<string, Value>();
    for (const [id, node] of inputs) {
      if (node.validity.badInput) return;
      if (
        node instanceof HTMLInputElement &&
        ["radio", "checkbox"].includes(node.type)
      ) {
        if (node.defaultChecked !== node.checked) values.set(id, node.checked);
      } else {
        const original =
          node instanceof HTMLSelectElement
            ? (
                Array.from(node.options).find((o) => o.defaultSelected) ||
                node.options[0]
              )?.value
            : node.defaultValue;
        if (node.value !== original) {
          if (node.type === "password" || node.type === "file") return;
          values.set(id, node.value);
        }
      }
    }
    drafts.set(key, values);
  }
  return drafts;
}

export function restoreDrafts(
  panel: HTMLElement,
  drafts: Drafts,
  mark: (form: HTMLFormElement) => void,
) {
  for (const form of panel.querySelectorAll("form")) {
    const key = groupKey(form);
    const values = drafts.get(key);
    const inputs = values && fields(form);
    if (!values || !inputs) continue;
    for (const [id, val] of values) {
      const node = inputs.get(id);
      if (!node) continue;
      if (typeof val === "boolean" && node instanceof HTMLInputElement)
        node.checked = val;
      else node.value = String(val);
      if (typeof val === "boolean" || node.value === val) values.delete(id);
      for (let p = node.parentElement; p && p !== panel; p = p.parentElement) {
        if (p instanceof HTMLDetailsElement) p.open = true;
      }
    }
    mark(form);
    if (!values.size) drafts.delete(key);
  }
  return drafts.size === 0;
}
