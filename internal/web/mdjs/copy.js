// A copy button on each code block of a board's Markdown file, as mo has.
// The page is sandboxed (an origin of its own), where the async clipboard
// may be refused: then the selection is copied the old way.
(function () {
  function copyText(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text).catch(function () { return fallback(text); });
    }
    return fallback(text);
  }
  function fallback(text) {
    var t = document.createElement("textarea");
    t.value = text;
    t.setAttribute("readonly", "");
    t.style.position = "fixed";
    t.style.opacity = "0";
    document.body.appendChild(t);
    t.select();
    var ok = document.execCommand("copy");
    document.body.removeChild(t);
    return ok ? Promise.resolve() : Promise.reject(new Error("copy refused"));
  }
  // The icons (GitHub's octicons copy and check, 16px), drawn as SVG
  // elements: no picture is fetched.
  var NS = "http://www.w3.org/2000/svg";
  var COPY = "M0 6.75C0 5.784.784 5 1.75 5h1.5a.75.75 0 0 1 0 1.5h-1.5a.25.25 0 0 0-.25.25v7.5c0 .138.112.25.25.25h7.5a.25.25 0 0 0 .25-.25v-1.5a.75.75 0 0 1 1.5 0v1.5A1.75 1.75 0 0 1 9.25 16h-7.5A1.75 1.75 0 0 1 0 14.25Z M5 1.75C5 .784 5.784 0 6.75 0h7.5C15.216 0 16 .784 16 1.75v7.5A1.75 1.75 0 0 1 14.25 11h-7.5A1.75 1.75 0 0 1 5 9.25Zm1.75-.25a.25.25 0 0 0-.25.25v7.5c0 .138.112.25.25.25h7.5a.25.25 0 0 0 .25-.25v-7.5a.25.25 0 0 0-.25-.25Z";
  var CHECK = "M13.78 4.22a.75.75 0 0 1 0 1.06l-7.25 7.25a.75.75 0 0 1-1.06 0L2.22 9.28a.751.751 0 0 1 .018-1.042.751.751 0 0 1 1.042-.018L6 10.94l6.72-6.72a.75.75 0 0 1 1.06 0Z";
  function icon(b, d, label, done) {
    var svg = document.createElementNS(NS, "svg");
    svg.setAttribute("viewBox", "0 0 16 16");
    svg.setAttribute("width", "16");
    svg.setAttribute("height", "16");
    svg.setAttribute("aria-hidden", "true");
    var p = document.createElementNS(NS, "path");
    p.setAttribute("d", d);
    p.setAttribute("fill", "currentColor");
    svg.appendChild(p);
    b.replaceChildren(svg);
    b.setAttribute("aria-label", label);
    b.title = label;
    b.classList.toggle("done", done);
  }
  document.querySelectorAll("pre > code").forEach(function (code) {
    var b = document.createElement("button");
    b.type = "button";
    b.className = "copy";
    icon(b, COPY, "コピー", false);
    b.addEventListener("click", function () {
      copyText(code.textContent).then(function () { icon(b, CHECK, "コピーしました", true); },
        function () { b.title = "コピーできません"; b.setAttribute("aria-label", "コピーできません"); });
      setTimeout(function () { icon(b, COPY, "コピー", false); }, 1500);
    });
    code.parentNode.appendChild(b);
  });
})();
