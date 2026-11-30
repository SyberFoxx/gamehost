// Two behaviours only: reveal sections once, and copy the install command.
// Nothing runs on a loop.

const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const targets = document.querySelectorAll(".reveal");

if (reduced || !("IntersectionObserver" in window)) {
  targets.forEach((el) => el.classList.add("in"));
} else {
  const observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        entry.target.classList.add("in");
        observer.unobserve(entry.target);
      }
    },
    { rootMargin: "0px 0px -12% 0px" }
  );
  targets.forEach((el) => observer.observe(el));
}

for (const button of document.querySelectorAll(".copy")) {
  const label = button.querySelector(".copy-label");
  const original = label.textContent;

  button.addEventListener("click", async () => {
    const text = button.dataset.copy ?? "";
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      label.textContent = "Select and copy";
      return;
    }
    button.dataset.copied = "true";
    label.textContent = "Copied";
    window.setTimeout(() => {
      button.dataset.copied = "false";
      label.textContent = original;
    }, 1600);
  });
}
