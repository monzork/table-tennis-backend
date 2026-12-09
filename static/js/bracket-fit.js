// Shrinks a knockout bracket that is wider than its card so all rounds show.
// Below 60% the names stop being readable, so from there it scrolls instead.
(function () {
  function fit() {
    document.querySelectorAll('.knockout-bracket').forEach(function (el) {
      el.style.zoom = '';
      if (el.scrollWidth > el.clientWidth) {
        el.style.zoom = Math.max(0.6, el.clientWidth / el.scrollWidth);
      }
    });
  }
  fit();
  window.addEventListener('resize', fit);
  document.addEventListener('htmx:after:settle', fit);
})();
