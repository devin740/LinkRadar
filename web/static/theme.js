// Applies the saved theme before first paint (no flash). Kept tiny and synchronous.
(function () {
  try {
    var t = localStorage.getItem("lr-theme");
    if (t === "light" || t === "dark") document.documentElement.setAttribute("data-theme", t);
  } catch (e) {}
})();
