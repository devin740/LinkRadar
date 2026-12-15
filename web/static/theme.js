// Run before the first paint. A visitor's explicit System choice overrides
// the site default and leaves color selection to the browser, including live changes.
(function () {
  "use strict";
  var root = document.documentElement, key = "lr-theme";
  function apply(choice) {
    if (choice !== "dark" && choice !== "light" && choice !== "auto") choice = root.dataset.defaultTheme;
    if (choice === "dark" || choice === "light") root.dataset.theme = choice;
    else {
      choice = "auto";
      root.removeAttribute("data-theme");
    }
    root.dataset.preference = choice;
    document.querySelectorAll("[data-theme-set]").forEach(function (button) {
      button.setAttribute("aria-pressed", String(button.dataset.themeSet === choice));
    });
  }
  var saved;
  try { saved = localStorage.getItem(key); } catch (e) {}
  apply(saved);
  window.addEventListener("storage", function (e) {
    if (e.key === key || e.key === null) apply(e.newValue);
  });
  document.addEventListener("DOMContentLoaded", function () {
    apply(root.dataset.preference);
    document.querySelectorAll("[data-theme-set]").forEach(function (button) {
      button.addEventListener("click", function () {
        var choice = button.dataset.themeSet;
        apply(choice);
        try { localStorage.setItem(key, choice); } catch (e) {}
        var menu = button.closest("details");
        menu.open = false;
        menu.querySelector("summary").focus({preventScroll:true});
      });
    });
  });
})();
