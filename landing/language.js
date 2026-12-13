const toggle = document.querySelector("#degu-language");
const translations = [];

for (const [selector, attribute, key] of [
  ["[data-es]", null, "es"],
  ["[data-alt-es]", "alt", "altEs"],
  ["[data-label-es]", "aria-label", "labelEs"],
]) {
  for (const element of document.querySelectorAll(selector)) {
    const en = attribute ? element.getAttribute(attribute) : element.textContent;
    translations.push({ element, attribute, en, es: element.dataset[key] });
  }
}

function showLanguage(language) {
  document.documentElement.lang = language;
  for (const translation of translations) {
    const { element, attribute } = translation;
    if (attribute) element.setAttribute(attribute, translation[language]);
    else element.textContent = translation[language];
  }

  const next = language === "en" ? "es" : "en";
  toggle.lang = next;
  toggle.textContent = next.toUpperCase();
  toggle.setAttribute("aria-label", next === "es" ? "Ver Degu en español" : "View Degu in English");
}

let preferred = navigator.language.startsWith("es") ? "es" : "en";
try {
  const saved = localStorage.getItem("lang");
  if (saved === "en" || saved === "es") preferred = saved;
} catch {
  /* Use the browser language when storage is unavailable. */
}

showLanguage(preferred);
toggle.hidden = false;
toggle.addEventListener("click", () => {
  showLanguage(toggle.lang);
  try {
    localStorage.setItem("lang", document.documentElement.lang);
  } catch {
    /* Session only. */
  }
});
