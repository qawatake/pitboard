// Draws the Mermaid blocks of a board's Markdown file (pre.mermaid), in
// the page's light or dark colors. securityLevel "strict": a diagram's
// labels are text, and a click in it runs nothing.
(function () {
  var dark = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
  window.mermaid.initialize({ startOnLoad: false, securityLevel: "strict", theme: dark ? "dark" : "default" });
  window.mermaid.run({ querySelector: "pre.mermaid" });
})();
