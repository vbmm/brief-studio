"use strict";

const $ = (id) => document.getElementById(id);
const shell = { account: null, selected: null, archive: [], loadingArchive: 0, loadingBrief: 0, loadingModels: 0, generating: false,
  marketRecap: false, composerProvider: "", composerModelsReady: false, quickGenerating: false };
const labelDate = new Intl.DateTimeFormat("fr-FR", { dateStyle: "long", timeStyle: "short" });
const labelBriefDate = new Intl.DateTimeFormat("fr-FR", {
  day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", timeZoneName: "short",
});
const labelRangeDate = new Intl.DateTimeFormat("fr-FR", { day: "numeric", month: "short", timeZone: "UTC" });
const labelPrice = new Intl.NumberFormat("fr-FR", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const textBytes = new TextEncoder();
const idPattern = /^[A-Za-z0-9_-]{1,128}$/;
const sourceProviders = ["discord", "x"];
const modelProviders = {
  chatgpt: { name: "ChatGPT", operator: "OpenAI", usage: "ton forfait ChatGPT" },
  claude: { name: "Claude", operator: "Anthropic", usage: "ton compte API Claude" },
  gemini: { name: "Gemini", operator: "Google", usage: "ton compte API Gemini" },
};
const modelProviderIDs = Object.keys(modelProviders);
const apiKeyProviders = ["claude", "gemini"];
const quickGEXLabels = { without: "Sans GEX", with: "GEX importé", public: "GEX public si disponible" };
let accountRead = 0;
let quickRead = 0;
let quickConnectionIssue = "";
let modelKeyBusy = "";
const sourceSettings = {};
const busySources = new Set();
const sourceSnapshotLimit = 16 * 1024;
const marketPath = "/api/sources/market";
const marketSnapshotLimit = 16 * 1024;
let sourceRead = 0;
let marketRead = 0;
let marketSnapshot;
let scheduleVisit = 0;
let scheduleSaving = false;
let scheduleState;
let scheduleModelsReady = false;
let scheduleLoadingCatalog = false;
let scheduleModelRead = 0;
let scheduleBriefId = "";
let manualVisit = 0;
let manualBusy = false;
let manualDraft = null;
let manualExpiryTimer;
let manualRestartMessage = "";
const manualExpiryMessage = "Ce prompt a expiré. Tes réglages sont conservés. Prépare un nouveau prompt.";
let guideVisit = 0;
let guideCompletionStarted = false;
let guidedBrief = false;
const guidedLoginKey = "brief-studio-guided-login";
let returnToComposer = false;
let updateState;
let updateTimer;
let updateRead = 0;
let updateChanging = false;
let releaseNews = null;
let releaseNewsSaving = false;

class APIError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

async function api(path, method = "GET", body) {
  const headers = { Accept: "application/json", "X-BriefStudio-Request": "1" };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  let response;
  try {
    response = await fetch(path, {
      method, headers, credentials: "same-origin", redirect: "error", cache: "no-store",
      body: body === undefined || body instanceof Blob ? body : JSON.stringify(body),
    });
  } catch {
    throw new APIError(0, "Impossible de joindre Brief Studio. Vérifie que le lanceur est toujours ouvert.");
  }
  const payload = response.status === 204 ? null : await response.json().catch(() => null);
  if (!response.ok) {
    const message = typeof payload?.error === "string" && payload.error.trim() ? payload.error.slice(0, 600) : null;
    throw new APIError(response.status, message || "Brief Studio n’a pas pu terminer cette action.");
  }
  return payload;
}

function node(tag, content) {
  const element = document.createElement(tag);
  if (content !== undefined) element.textContent = content;
  return element;
}

function validHTTPS(value) {
  if (typeof value !== "string" || value.length > 2048) return null;
  try {
    const url = new URL(value);
    return url.protocol === "https:" && !url.username && !url.password ? url : null;
  } catch {
    return null;
  }
}

function sourceLink(text, target) {
  const url = validHTTPS(target);
  if (!url) return document.createTextNode(text);
  const link = node("a", text);
  link.href = url.href;
  link.target = "_blank";
  link.rel = "noopener noreferrer";
  return link;
}

function status(id, message = "", kind = "info") {
  const element = $(id);
  element.textContent = message;
  element.dataset.kind = kind;
  element.hidden = !message;
}

function errorMessage(error) {
  return error instanceof Error ? error.message : "Une erreur est survenue.";
}

function formatDate(value) {
  if (typeof value !== "string") return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : labelDate.format(date);
}

function fillInline(element, text, allowLinks) {
  // Model output and imported content create text nodes, never executable markup.
  const tokens = /(!)?\[([^\]\n]+)\]\(([^\s<>)]+)\)|\*\*([^*\n]+)\*\*|`([^`\n]+)`|(https:\/\/[^\s<>()\]"']+)/g;
  let cursor = 0;
  for (const token of text.matchAll(tokens)) {
    element.append(text.slice(cursor, token.index));
    if (token[2]) {
      element.append(allowLinks && !token[1] ? sourceLink(token[2], token[3]) : token[2]);
    } else if (token[4]) {
      element.append(node("strong", token[4]));
    } else if (token[5]) {
      element.append(node("code", token[5]));
    } else {
      const url = token[6].replace(/[.,;:!?]+$/, "");
      element.append(allowLinks ? sourceLink(url, url) : url, token[6].slice(url.length));
    }
    cursor = token.index + token[0].length;
  }
  element.append(text.slice(cursor));
}

function formatted(tag, text, allowLinks = true) {
  const element = node(tag);
  fillInline(element, text, allowLinks);
  return element;
}

function formatReport(brief) {
  const content = document.createDocumentFragment();
  const contents = document.createDocumentFragment();
  const localGex = typeof brief.localGex === "string" && brief.localGex.length <= 16 * 1024
    ? brief.localGex.trim() : "";
  const text = localGex ? brief.text.trimEnd() + "\n\n" + localGex : brief.text;
  const lines = text.replace(/\r\n?/g, "\n").trimStart().split("\n");
  if (/^#\s/.test(lines[0])) lines.shift();
  const heading = /^(#{1,6})\s+(.+)$/;
  const listItem = /^\s*(?:[-*+•]|(\d+)\.)\s+(.+)$/;
  const divider = /^(?:-{3,}|\*{3,}|_{3,})$/;
  const cells = (line) => line.trim().replace(/^\||\|$/g, "").split("|").map((cell) => cell.trim());
  const isTable = (i) => lines[i]?.trim().startsWith("|")
    && cells(lines[i + 1] || "").every((cell) => /^:?-{3,}:?$/.test(cell));
  const isBlock = (i) => {
    const line = lines[i];
    return !line?.trim() || heading.test(line) || listItem.test(line)
      || divider.test(line.trim()) || line.startsWith(">") || line.startsWith("```") || isTable(i);
  };

  let at = 0;
  let sections = 0;
  const addSection = (element) => {
    element.id = "section-" + (++sections);
    element.tabIndex = -1;
    const link = node("a", element.textContent);
    link.href = "#" + element.id;
    const entry = node("li");
    entry.append(link);
    contents.append(entry);
  };
  while (at < lines.length) {
    const line = lines[at];
    const title = line.match(heading);
    const item = line.match(listItem);
    if (!line.trim()) {
      at++;
    } else if (title) {
      const level = Math.max(2, Math.min(4, title[1].length));
      const element = formatted("h" + level, title[2], false);
      if (level === 2) addSection(element);
      content.append(element);
      at++;
    } else if (item) {
      const ordered = Boolean(item[1]);
      const list = node(ordered ? "ol" : "ul");
      if (ordered) list.start = Number(item[1]);
      let next;
      while ((next = lines[at]?.match(listItem)) && Boolean(next[1]) === ordered) {
        list.append(formatted("li", next[2]));
        at++;
      }
      content.append(list);
    } else if (divider.test(line.trim())) {
      content.append(node("hr"));
      at++;
    } else if (line.startsWith(">")) {
      const paragraphs = [];
      while (lines[at]?.startsWith(">")) paragraphs.push(lines[at++].replace(/^>\s?/, ""));
      content.append(formatted("blockquote", paragraphs.join("\n")));
    } else if (line.startsWith("```")) {
      const source = [];
      at++;
      while (at < lines.length && !lines[at].startsWith("```")) source.push(lines[at++]);
      if (at < lines.length) at++;
      const pre = node("pre");
      pre.append(node("code", source.join("\n")));
      content.append(pre);
    } else if (isTable(at)) {
      const table = node("table");
      const head = table.createTHead().insertRow();
      for (const cell of cells(line)) {
        const th = formatted("th", cell);
        th.scope = "col";
        head.append(th);
      }
      at += 2;
      const body = table.createTBody();
      while (lines[at]?.trim().startsWith("|")) {
        const row = body.insertRow();
        for (const cell of cells(lines[at++])) row.append(formatted("td", cell));
      }
      const wrapper = node("div");
      wrapper.className = "table-wrap";
      wrapper.append(table);
      content.append(wrapper);
    } else {
      const paragraphs = [line];
      at++;
      while (!isBlock(at)) paragraphs.push(lines[at++]);
      content.append(formatted("p", paragraphs.join(" ")));
    }
  }

  const sources = Array.isArray(brief.sources) ? brief.sources.slice(0, 100).filter(
    (source) => typeof source?.label === "string" && source.label.trim()
      && source.label.length <= 240 && validHTTPS(source.url)
  ) : [];
  if (sources.length) {
    const title = node("h2", "Sources");
    addSection(title);
    const links = node("ul");
    for (const source of sources) {
      const item = node("li");
      item.append(sourceLink(source.label, source.url));
      links.append(item);
    }
    content.append(title, links);
  }
  return { content, contents };
}

function briefPath(id) {
  return "/api/briefs/" + encodeURIComponent(id);
}

function focusBrief() {
  $("brief").focus({ preventScroll: true });
  window.scrollTo(0, 0);
}

function briefTime(value) {
  const time = node("time", labelBriefDate.format(Date.parse(value)));
  time.dateTime = value;
  return time;
}

function observationCard(symbol, name, instrument, cutoff) {
  const quote = instrument?.quote;
  const quoteDate = typeof quote?.observedAt === "string" ? Date.parse(quote.observedAt) : NaN;
  const hasQuote = quoteDate > 0 && quoteDate <= cutoff && Number.isFinite(quote.price) && quote.price > 0;
  const rth = instrument?.rth;
  const sessionDay = typeof rth?.date === "string" && /^\d{4}-\d{2}-\d{2}$/.test(rth.date) ? Date.parse(rth.date) : NaN;
  const hasSession = sessionDay > 0 && sessionDay <= cutoff && Number.isFinite(rth?.close) && rth.close > 0;

  const card = node("div");
  card.className = "observation-card";
  card.dataset.instrument = symbol;
  const heading = node("h3", symbol + " · " + name);
  heading.className = "observation-name";
  card.append(heading);

  const note = node("p");
  note.className = "observation-note";
  if (!hasQuote && !hasSession) {
    note.textContent = "Observation indisponible";
    card.append(note);
    return card;
  }

  const price = node("p", labelPrice.format(hasQuote ? quote.price : rth.close));
  price.className = "observation-price";
  if (hasQuote) {
    const label = quote.status === "last_observation" ? "Dernière cotation · " : "Cotation différée · ";
    note.append(label, briefTime(quote.observedAt));
  } else {
    const date = node("time", labelRangeDate.format(sessionDay));
    date.dateTime = rth.date;
    note.append("Clôture RTH du ", date);
  }
  card.append(price, note);
  if (hasSession && Number.isFinite(rth.low) && rth.low > 0 && Number.isFinite(rth.high) &&
      rth.low <= rth.close && rth.close <= rth.high) {
    const range = node("p");
    range.className = "observation-range";
    const date = node("time", labelRangeDate.format(sessionDay));
    date.dateTime = rth.date;
    range.append("RTH du ", date, " · ", labelPrice.format(rth.low), " à ", labelPrice.format(rth.high));
    card.append(range);
  }
  const { label, url } = instrument?.source || {};
  if (typeof label === "string" && label.trim() && label.length <= 240) {
    const source = node("p");
    source.className = "observation-source";
    source.append(sourceLink(label, url));
    card.append(source);
  }
  return card;
}

function showQuickCalendar(context, cutoff) {
  const calendar = $("quick-calendar");
  calendar.hidden = !Number.isFinite(cutoff);
  calendar.replaceChildren();
  if (calendar.hidden) return;

  const now = Date.now();
  let next = null;
  let nextDate = Infinity;
  const entries = Array.isArray(context.calendar) ? context.calendar.slice(0, 64) : [];
  for (const event of entries) {
    if (typeof event?.title !== "string" || !event.title.trim() || event.title.length > 240 ||
        typeof event.scheduledAt !== "string") continue;
    const date = Date.parse(event.scheduledAt);
    if (date > cutoff && date > now && date < nextDate) {
      next = event;
      nextDate = date;
    }
  }
  calendar.append(node("strong", "Calendrier du relevé"));
  if (next) {
    calendar.append(sourceLink(next.title, next.source?.url), " · ", briefTime(next.scheduledAt));
  } else {
    const summary = entries.length ? "Aucun horaire à venir dans ce relevé." : "Pas d’horaire archivé dans ce relevé.";
    calendar.append(summary);
  }
  if (Array.isArray(context.calendarMissing) && context.calendarMissing.length) {
    const coverage = node("span", "Couverture partielle");
    coverage.className = "quick-calendar-coverage";
    calendar.append(coverage);
  }
}

function showQuickBrief(brief, sample) {
  const context = brief.context;
  const cutoff = context?.schema === "brief-studio/context/v1" && typeof context.cutoff === "string"
    ? Date.parse(context.cutoff) : NaN;
  const hasContext = cutoff > 0 && cutoff <= Date.now() && !sample;
  $("quick-session").textContent = sample ? "Exemple · données fictives"
    : brief.marketClosed === true ? "Synthèse de marché fermé"
    : hasContext ? "Brief de séance" : "Édition archivée";
  $("quick-cutoff-label").hidden = !hasContext;
  if (hasContext) {
    $("quick-cutoff").dateTime = context.cutoff;
    $("quick-cutoff").textContent = labelBriefDate.format(cutoff);
  }
  $("quick-fallback").hidden = hasContext;
  const items = $("observation-items");
  items.hidden = !hasContext;
  items.replaceChildren();
  if (hasContext) {
    items.append(observationCard("NQ", "Nasdaq 100", context.instruments?.NQ, cutoff),
      observationCard("ES", "S&P 500", context.instruments?.ES, cutoff));
  }
  showQuickCalendar(context, hasContext ? cutoff : NaN);
}

function ownBrief(id, brief) {
  if (typeof id !== "string" || !idPattern.test(id) || brief?.schema !== "nq-es-brief/v1"
      || typeof brief.title !== "string" || !brief.title.trim() || brief.title.length > 240
      || typeof brief.text !== "string" || !brief.text.trim() || brief.text.length > 1024 * 1024) {
    throw new Error("Ce brief ne peut pas être affiché.");
  }
  const { content, contents } = formatReport(brief);
  shell.selected = id;
  $("brief-title").textContent = brief.title;
  const date = formatDate(brief.generatedAt);
  $("brief-date").textContent = date;
  $("brief-date").hidden = !date;
  if (date) $("brief-date").dateTime = brief.generatedAt;
  $("demo-tag").hidden = id !== "sample" && brief.marketClosed !== true;
  $("demo-tag").textContent = id === "sample" ? "Exemple" : "Marché fermé";
  $("brief-text").replaceChildren(content);
  $("toc").hidden = !contents.childNodes.length;
  $("toc-items").replaceChildren(contents);
  $("toc").parentElement.classList.toggle("no-toc", $("toc").hidden);
  $("export-link").href = briefPath(id) + "/export";
  showQuickBrief(brief, id === "sample");
  $("welcome").hidden = true;
  $("reading").hidden = false;
  for (const entry of document.querySelectorAll(".archive-entry")) {
    if (entry.dataset.id === id) entry.setAttribute("aria-current", "page");
    else entry.removeAttribute("aria-current");
  }
}

async function selectBrief(id, focus = true) {
  const attempt = ++shell.loadingBrief;
  status("notice", "Ouverture du brief…");
  try {
    const result = await api(id === "sample" ? "/api/sample" : briefPath(id));
    if (attempt !== shell.loadingBrief) return;
    ownBrief(id, result);
    status("notice");
    if (focus) {
      setLibraryOpen(false);
      if (!document.querySelector("dialog[open]")) focusBrief();
    }
  } catch (error) {
    if (attempt === shell.loadingBrief) {
      if (!shell.selected) $("welcome").hidden = false;
      status("notice", errorMessage(error), "error");
    }
  }
}

function setLibraryOpen(open) {
  $("archive").dataset.libraryOpen = String(open);
  $("archive-toggle").setAttribute("aria-expanded", String(open));
}

function searchText(value) {
  return value.normalize("NFD").replace(/\p{M}/gu, "").toLocaleLowerCase("fr");
}

function renderArchive() {
  const list = document.createDocumentFragment();
  const terms = searchText($("history-search").value).trim().split(/\s+/).filter(Boolean);
  for (const item of shell.archive) {
    const date = formatDate(item.generatedAt);
    const indexed = searchText(`${item.title} ${date} ${date ? item.generatedAt.slice(0, 10) : ""}`);
    if (!terms.every((term) => indexed.includes(term))) continue;
    const entry = node("button", item.title);
    entry.type = "button";
    entry.className = "archive-entry";
    entry.dataset.id = item.id;
    if (shell.selected === item.id) entry.setAttribute("aria-current", "page");
    if (date) entry.append(node("span", date));
    entry.addEventListener("click", () => { void selectBrief(item.id); });
    const row = node("li");
    row.append(entry);
    list.append(row);
  }
  const empty = !list.childNodes.length;
  $("brief-list").replaceChildren(list);
  $("history-search-field").hidden = !shell.archive.length;
  $("empty-library").textContent = shell.archive.length ? "Aucun brief ne correspond à ta recherche." : "Aucun brief enregistré.";
  $("empty-library").hidden = !empty;
}

async function refreshArchive() {
  const attempt = ++shell.loadingArchive;
  const rows = await api("/api/briefs");
  if (attempt === shell.loadingArchive) {
    if (!Array.isArray(rows)) throw new Error("La bibliothèque locale ne peut pas être affichée.");
    shell.archive = rows.slice(0, 400).filter((item) => typeof item?.id === "string" && idPattern.test(item.id)
      && item.id !== "sample" && typeof item.title === "string" && item.title.trim() && item.title.length <= 240);
    renderArchive();
  }
  return shell.archive[0]?.id;
}

function eligibleProviders(state) {
  return modelProviderIDs.filter((provider) => provider === "chatgpt"
    ? state?.connected === true && state?.profile?.canUsePlan === true
    : state?.modelProviders?.[provider]?.configured === true);
}

function option(label, value) {
  const item = node("option", label);
  item.value = value;
  return item;
}

function fillProviders(picker, available, requested) {
  const choices = available.map((id) => option(modelProviders[id].name, id));
  if (requested && !available.includes(requested)) {
    const unavailable = option(modelProviders[requested].name + " · connexion requise", requested);
    unavailable.disabled = true;
    choices.unshift(unavailable);
  }
  picker.replaceChildren(...choices);
  picker.value = requested || available[0] || "";
}

function fillComposerProviders(available, requested) {
  const picker = $("provider-picker");
  fillProviders(picker, available, requested === "manual" ? "" : requested);
  for (const item of picker.options) {
    if (!item.disabled) item.textContent = `Rédaction avec ${modelProviders[item.value].name}`;
  }
  picker.append(option("Copier-coller · sans clé API", "manual"));
  if (requested === "manual" || (!requested && available.length === 0)) picker.value = "manual";
}

async function modelChoices(provider) {
  const models = await api("/api/models?provider=" + encodeURIComponent(provider));
  const choices = Array.isArray(models) ? models.filter(
    (model) => typeof model?.id === "string" && model.id.trim() && model.id.length < 160
      && typeof model.displayName === "string" && model.displayName.trim()
  ) : [];
  if (!choices.length) throw new Error("Aucun modèle disponible pour " + modelProviders[provider].name + ".");
  return choices;
}

function fillModels(picker, choices, selected, requireSelection = false) {
  const options = choices.map((choice) => option(choice.displayName.slice(0, 150), choice.id));
  const present = choices.some((choice) => choice.id === selected);
  if (selected && !present && requireSelection) options.unshift(option("Choisir un modèle", ""));
  picker.replaceChildren(...options);
  if (present) picker.value = selected;
  return present;
}

function modelKeyControls() {
  const available = shell.account?.modelKeyVaultAvailable === true;
  $("model-key-vault-warning").hidden = available;
  $("account-close").disabled = Boolean(modelKeyBusy);
  for (const provider of apiKeyProviders) {
    const configured = shell.account?.modelProviders?.[provider]?.configured === true;
    const indicator = $(`model-key-state-${provider}`);
    indicator.textContent = configured ? "Clé enregistrée" : "Non configuré";
    indicator.dataset.active = String(configured);
    $(`model-key-${provider}`).disabled = !available || Boolean(modelKeyBusy);
    const save = $(`model-key-save-${provider}`);
    save.disabled = !available || Boolean(modelKeyBusy);
    save.textContent = configured ? "Vérifier et remplacer" : "Vérifier et enregistrer";
    const remove = $(`model-key-remove-${provider}`);
    remove.hidden = !configured;
    remove.disabled = !available || Boolean(modelKeyBusy);
    $(`model-key-form-${provider}`).setAttribute("aria-busy", String(modelKeyBusy === provider));
  }
}

function forgetModelKeys() {
  for (const provider of apiKeyProviders) $(`model-key-${provider}`).value = "";
}

function openAccount() {
  closeGuide();
  const attempt = ++accountRead;
  const dialog = $("account");
  forgetModelKeys();
  status("account-status");
  for (const provider of apiKeyProviders) status(`model-key-status-${provider}`);
  modelKeyControls();
  dialog.showModal();
  void api("/api/state").then((state) => {
    if (dialog.open && attempt === accountRead) syncAccount(state);
  }).catch((error) => {
    if (dialog.open && attempt === accountRead) status("account-status", errorMessage(error), "error");
  });
}

async function changeModelKey(provider, remove = false) {
  if (modelKeyBusy || shell.account?.modelKeyVaultAvailable !== true) return;
  const input = $(`model-key-${provider}`);
  const key = remove ? "" : input.value.trim();
  const statusID = `model-key-status-${provider}`;
  if (!remove && (!key || key.length > 4096)) {
    status(statusID, "Saisis une clé API valide.", "error");
    return;
  }
  input.value = "";
  ++accountRead;
  modelKeyBusy = provider;
  modelKeyControls();
  status(statusID, remove ? "Retrait de la clé…" : "Vérification du catalogue…");
  try {
    syncAccount(await api("/api/model-keys/" + provider, "POST", { key }));
    quickConnectionIssue = "";
    renderQuickGeneration();
    status(statusID, remove ? "Clé retirée." : "Clé vérifiée et enregistrée.");
  } catch (error) {
    // Key operations may surface provider failures. Avoid echoing their diagnostics.
    const message = error?.status === 400 || error?.status === 401 || error?.status === 403 || error?.status === 422
      ? "Vérifie cette clé et les permissions du compte API."
      : error?.status === 429 ? "Limite de l’API atteinte. Réessaie plus tard."
        : remove ? "La clé n’a pas pu être retirée." : "La clé n’a pas pu être vérifiée ou enregistrée.";
    status(statusID, message, "error");
  } finally {
    modelKeyBusy = "";
    modelKeyControls();
    input.focus();
  }
}

function syncAccount(state) {
  ++quickRead;
  shell.account = state;
  const identity = state.profile?.name || state.profile?.email || "Compte ChatGPT";
  $("account-identity").textContent = state.connected
    ? String(state.profile?.email || identity).slice(0, 250)
    : state.hasAccount
      ? "Autorise de nouveau ton compte ChatGPT pour continuer."
      : "Connecte ton compte pour rédiger des briefs avec ton forfait ChatGPT.";
  const persistence = $("account-persistence");
  const persistenceMessages = {
    remembered: "Connexion conservée sur cet ordinateur.",
    temporary: "Session temporaire accordée par OpenAI. Reconnecte-toi à son expiration.",
    "vault-unavailable": "Session active. Le coffre système n’a pas pu conserver la connexion.",
    "reauth-needed": "Reconnecte ton compte ChatGPT pour continuer."
  };
  persistence.textContent = persistenceMessages[state.persistence] || state.storageWarning || "";
  persistence.hidden = persistence.textContent === "";
  const reconnect = state.persistence === "reauth-needed";
  const signinLabel = reconnect ? "Reconnecter ChatGPT" : "Continuer avec ChatGPT";
  $("account-connect").textContent = signinLabel;
  $("composer-connect").textContent = signinLabel;
  $("account-signin").hidden = state.connected === true;
  $("account-remember").hidden = state.canRetryRemember !== true;
  $("signout-button").hidden = state.hasAccount !== true;
  $("version").textContent = typeof state.version === "string" ? "v" + state.version : "";
  modelKeyControls();
  renderQuickGeneration();
}

function quickSelection() {
  if (shell.account?.marketClosed === true) return { provider: "chatgpt", model: "", gexMode: "without", marketRecap: true };
  if (shell.account?.marketClosed !== false) return null;
  const settings = shell.account.lastGeneration;
  if (!settings || !Object.hasOwn(quickGEXLabels, settings.gexMode)) return null;
  if (settings.provider === "manual") return { provider: "manual", gexMode: settings.gexMode };
  if (!Object.hasOwn(modelProviders, settings.provider) || typeof settings.model !== "string" || !settings.model.trim()) return null;
  return { provider: settings.provider, model: settings.model, gexMode: settings.gexMode };
}

function renderQuickGeneration() {
  const selection = quickSelection();
  const panel = $("quick-generation");
  panel.hidden = !selection || Boolean(manualDraft || manualRestartMessage || (manualBusy && !shell.quickGenerating));
  const block = shell.account?.manualDraftActive ? "draft"
    : selection?.marketRecap ? "" : quickConnectionIssue === selection?.provider ? "connection" : shell.account?.quickGenerationBlock;
  $("new-button").classList.toggle("button-secondary", !panel.hidden && !block);
  if (panel.hidden) return;
  const messages = {
    draft: "Un brouillon est en cours. Reprends-le dans l’onglet où tu l’as préparé.",
    connection: "Rétablis la connexion dans Connexions IA ou modifie le fournisseur.",
    model: "Le dernier modèle est indisponible. Modifie le modèle pour continuer.",
    gex: "Le relevé GEX a expiré ou manque. Importe un relevé dans Sources ou modifie le mode GEX.",
  };
  const writer = selection.marketRecap ? "Marché fermé · Sans IA" : selection.provider === "manual"
    ? "Claude ou Gemini sans clé API" : `${modelProviders[selection.provider].name} · ${selection.model}`;
  $("quick-settings").textContent = [writer, quickGEXLabels[selection.gexMode], messages[block]].filter(Boolean).join(" · ");
  const busy = shell.generating || shell.quickGenerating || manualBusy;
  const button = $("quick-generate");
  button.textContent = selection.marketRecap ? "Générer la synthèse" : selection.provider === "manual" ? "Préparer le prompt" : "Générer le brief";
  button.hidden = Boolean(block);
  button.disabled = busy;
  $("quick-modify").hidden = block === "draft";
  $("quick-modify").disabled = busy;
  $("quick-connect").hidden = block !== "connection";
  $("quick-connect").disabled = busy;
}

async function refreshQuickGeneration() {
  const attempt = ++quickRead;
  try {
    const state = await api("/api/state");
    if (attempt === quickRead && typeof state?.connected === "boolean") syncAccount(state);
  } catch {
    // This background refresh can leave the current shortcut available. The
    // generation route still checks the current profile and trading session.
  }
}

function modifyQuickGeneration() {
  const selection = quickSelection();
  if (!selection) return;
  status("quick-status");
  openComposer({ settings: selection });
}

async function quickGenerate() {
  if ($("quick-generate").hidden || $("quick-generate").disabled || $("quick-generation").hidden) return;
  const selection = quickSelection();
  if (!selection) return;
  const manual = selection.provider === "manual";
  guidedBrief = false;
  shell.quickGenerating = true;
  renderQuickGeneration();
  composerControls();
  $("quick-generate").setAttribute("aria-busy", "true");
  status("quick-status", manual ? "Préparation du prompt…" : selection.marketRecap ? "Préparation de la synthèse…" : "Collecte et rédaction du brief…");
  try {
    if (manual) {
      shell.marketRecap = false;
      fillComposerProviders(eligibleProviders(shell.account), "manual");
      $("gex-mode").value = selection.gexMode;
      for (const id of ["composer-model-retry", "needs-account", "composer-signin", "generator"]) $(id).hidden = true;
      $("composer-cancel-actions").hidden = false;
      status("composer-intro", "Préparation du prompt Claude ou Gemini.");
      await prepareManual({ gexMode: selection.gexMode, quick: true });
    } else {
      await requestGeneration({ ...selection, quick: true });
    }
    status("quick-status");
  } catch (error) {
    if (!manual && !selection.marketRecap && [401, 403].includes(error?.status)) quickConnectionIssue = selection.provider;
    status("quick-status", errorMessage(error), "error");
  } finally {
    await refreshQuickGeneration();
    shell.quickGenerating = false;
    $("quick-generate").removeAttribute("aria-busy");
    renderQuickGeneration();
    composerControls();
  }
}

function rememberGuidedLogin(fromGuide) {
  try {
    if (fromGuide && shell.account?.onboardingComplete === false) sessionStorage.setItem(guidedLoginKey, "1");
    else sessionStorage.removeItem(guidedLoginKey);
  } catch {
    // The sign-in flow still works when this browser disallows tab storage.
  }
}

function takeGuidedLogin() {
  try {
    const pending = sessionStorage.getItem(guidedLoginKey) === "1";
    sessionStorage.removeItem(guidedLoginKey);
    return pending;
  } catch {
    return false;
  }
}

async function start() {
  const key = new URLSearchParams(location.hash.slice(1)).get("key");
  try {
    if (key) {
      await api("/api/bootstrap", "POST", { key });
      history.replaceState(null, "", location.pathname + location.search);
    }
    const state = await api("/api/state");
    if (typeof state?.connected !== "boolean") throw new Error("État de Brief Studio indisponible.");
    syncAccount(state);
    showReleaseNews(state.releaseNotes);
    const initialSelection = shell.loadingBrief;
    for (const id of ["account-button", "new-button", "sample-button", "guide-button", "updates-button", "sources-button", "schedule-button", "welcome-start", "welcome-sample", "welcome-guide"]) $(id).disabled = false;
    const auth = new URLSearchParams(location.search).get("auth");
    const returningFromAuth = auth === "ok" || auth === "error";
    const resumeGuidedBrief = returningFromAuth && takeGuidedLogin();
    if (!returningFromAuth) {
      if (state.onboardingComplete === false) openGuide();
      else if (releaseNews?.unread) openReleaseNews();
    }
    void refreshUpdate();
    let first = null;
    let archiveError = null;
    try {
      first = await refreshArchive();
    } catch (error) {
      archiveError = error;
    }
    if (shell.loadingBrief !== initialSelection) return;
    if (first) {
      const selection = selectBrief(first, false);
      const attempt = shell.loadingBrief;
      await selection;
      if (attempt !== shell.loadingBrief) return;
    } else {
      $("welcome").hidden = false;
      status("notice");
    }
    if (auth === "error") {
      status("notice", state.authError || "Connexion à ChatGPT non confirmée.", "error");
    } else if (auth === "ok" && state.connected) {
      status("notice", "Compte ChatGPT connecté.");
      if (resumeGuidedBrief && state.onboardingComplete === false && !document.querySelector("dialog[open]")) {
        openComposer({ fromGuide: true });
      }
    } else if (archiveError) {
      status("notice", errorMessage(archiveError), "error");
    }
  } catch (error) {
    const message = error.status === 401
      ? "Session locale expirée. Rouvre Brief Studio depuis le lanceur."
      : errorMessage(error);
    status("notice", message, "error");
    $("retry-button").hidden = error.status === 401;
  }
}

async function completeGuide(afterBrief = false) {
  if (shell.account?.onboardingComplete !== false || guideCompletionStarted) return;
  const visit = guideVisit;
  guideCompletionStarted = true;
  $("guide-done").disabled = true;
  status("guide-status", "Enregistrement…");
  try {
    await api("/api/onboarding", "POST", {});
    shell.account.onboardingComplete = true;
    $("guide-done").hidden = true;
    $("guide-start").textContent = "Nouveau brief";
    $("guide-close").textContent = "Fermer le guide";
    status("guide-status");
    if (!afterBrief && visit === guideVisit) closeGuide();
  } catch (error) {
    if (afterBrief && !$("guide").open) {
      status("notice", "Brief enregistré. Ouvre Bien démarrer et choisis Terminer le guide pour réessayer.", "error");
    } else {
      status("guide-status", errorMessage(error), "error");
    }
  } finally {
    guideCompletionStarted = false;
    $("guide-done").disabled = false;
  }
}

function closeGuide() {
  const dialog = $("guide");
  if (dialog.open) dialog.close();
}

function openGuide() {
  const dialog = $("guide");
  if (dialog.open) {
    $("guide-title").focus();
    return;
  }
  const unfinished = shell.account?.onboardingComplete === false;
  $("guide-done").hidden = !unfinished;
  $("guide-start").textContent = unfinished ? "Créer mon premier brief" : "Nouveau brief";
  $("guide-close").textContent = unfinished ? "Plus tard" : "Fermer le guide";
  $("guide-details").open = false;
  $("guide-options").open = false;
  if (!guideCompletionStarted) status("guide-status");
  dialog.showModal();
  $("guide-title").focus();
  ++guideVisit;
}

function loadGuideKnowledge() {
  const visit = guideVisit;
  const current = () => $("guide").open && $("guide-options").open && guideVisit === visit;
  const recent = $("guide-knowledge-list");
  recent.replaceChildren();
  recent.hidden = true;
  status("guide-knowledge-status", "Vérification de la base locale…");
  void api("/api/knowledge").then((data) => {
    if (!current()) return;
    if (!Number.isSafeInteger(data?.snapshots) || data.snapshots < 0) throw new Error("État local indisponible.");
    if (data.snapshots === 0) {
      status("guide-knowledge-status", "Aucun relevé enregistré pour l’instant.");
      return;
    }
    const latest = formatDate(data.latestCutoff);
    const count = data.snapshots === 1 ? "1 relevé enregistré" : `${data.snapshots} relevés enregistrés`;
    status("guide-knowledge-status", latest ? `${count} · dernier relevé le ${latest}.` : count + ".");
    for (const item of Array.isArray(data.recent) ? data.recent.slice(0, 5) : []) {
      const date = formatDate(item?.cutoff);
      if (typeof item?.title !== "string" || !item.title.trim() || !date) continue;
      recent.append(node("li", `${item.title.slice(0, 240)} · ${date}`));
    }
    recent.hidden = !recent.childNodes.length;
  }).catch(() => {
    if (current()) status("guide-knowledge-status", "État de la base locale indisponible.");
  });
}

function openComposer({ fromGuide = false, returnFromAccount = false, settings = null } = {}) {
  if (shell.quickGenerating && !manualBusy && !manualDraft) return;
  closeGuide();
  const dialog = $("composer");
  if (dialog.open) return;
  expireManualDraftIfNeeded();
  const continuingDraft = Boolean(manualBusy || manualDraft || manualRestartMessage || returnFromAccount);
  guidedBrief = shell.account?.onboardingComplete === false &&
    (fromGuide || (continuingDraft && guidedBrief));
  dialog.showModal();
  if (manualDraft) {
    if (!manualBusy) {
      const replyStep = manualDraft.replyStep || $("manual-reply").value;
      if (replyStep) focusManualReplyOnResume();
      $(replyStep ? "manual-reply" : "manual-prompt").focus();
    }
  } else if (!manualBusy) {
    void refreshComposer(manualRestartMessage, settings);
  }
}

async function refreshComposer(message = "", settings = null) {
  const attempt = ++shell.loadingModels;
  const dialog = $("composer");
  const requested = settings?.provider || $("provider-picker").value;
  if (settings) {
    $("gex-mode").value = settings.gexMode;
    $("composer-options").open = true;
  }
  shell.marketRecap = false;
  shell.composerModelsReady = false;
  $("composer-model-retry").hidden = true;
  $("generator").hidden = true;
  $("composer-cancel-actions").hidden = false;
  $("needs-account").hidden = true;
  $("composer-signin").hidden = true;
  status("composer-intro");
  status("composer-status", "Vérification de la séance…");
  try {
    const state = await api("/api/state");
    if (!dialog.open || attempt !== shell.loadingModels) return;
    if (typeof state?.marketClosed !== "boolean") throw new Error("L’état du marché est indisponible. Réessaie dans un instant.");
    syncAccount(state);
    const recap = state.marketClosed === true;
    shell.marketRecap = recap;
    $("model-field").hidden = recap;
    $("provider-field").hidden = recap;
    $("composer-manage").hidden = recap;
    $("provider-picker").disabled = recap;
    $("generate-button").textContent = recap ? "Générer la synthèse" : "Générer";
    showGexCoverage();
    void refreshMarketSnapshot().catch(() => {});
    $("generator").hidden = false;
    $("composer-cancel-actions").hidden = true;
    if (recap) {
      status("composer-intro", "Marché fermé. La synthèse reprend les dernières observations vérifiées et se prépare sans IA.");
      $("note-privacy").textContent = "La note reste dans la synthèse locale et son export.";
      composerControls();
      status("composer-status", message, message ? "error" : "info");
      $("generate-button").focus();
      return;
    }
    const providers = eligibleProviders(state);
    const preferred = requested === "manual" || providers.includes(requested) ? requested : providers[0];
    fillComposerProviders(providers, preferred);
    $("provider-picker").focus();
    const loading = selectComposerMode(settings && settings.provider === preferred ? settings.model : "");
    const selection = shell.loadingModels;
    await loading;
    if (message && dialog.open && selection === shell.loadingModels && $("composer-status").dataset.kind !== "error") {
      status("composer-status", message, "error");
    }
  } catch (error) {
    if (dialog.open && attempt === shell.loadingModels) {
      status("composer-status", errorMessage(error), "error");
      $("composer-model-retry").textContent = "Réessayer";
      $("composer-model-retry").hidden = false;
    }
  }
}

function isManualMode() {
  return !shell.marketRecap && $("provider-picker").value === "manual";
}

async function selectComposerMode(preferredModel = "") {
  $("needs-account").hidden = true;
  $("composer-signin").hidden = true;
  if (!isManualMode()) {
    await loadComposerModels(preferredModel);
    return;
  }
  ++shell.loadingModels;
  shell.composerModelsReady = false;
  $("composer-model-retry").hidden = true;
  status("composer-intro", "Prépare un prompt, envoie-le à Claude ou Gemini, puis colle la réponse dans Brief Studio.");
  $("note-privacy").textContent = "Prépare le prompt à partir des sources actives. Tu pourras le vérifier avant de le copier dans le chat de ton choix.";
  status("composer-status");
  composerControls();
}

function composerControls() {
  const manual = isManualMode();
  const busy = shell.generating || shell.quickGenerating || manualBusy;
  $("manual-settings-step").hidden = !manual;
  $("provider-picker").disabled = busy || shell.marketRecap;
  $("model-field").hidden = shell.marketRecap || manual;
  $("model-picker").disabled = busy || shell.marketRecap || manual || !shell.composerModelsReady;
  $("generate-button").disabled = busy || (!shell.marketRecap && !manual && (!shell.composerModelsReady || !$("model-picker").value));
  const prepareLabel = manualRestartMessage ? "Préparer un nouveau prompt" : "Préparer le prompt";
  $("generate-button").textContent = shell.marketRecap ? "Générer la synthèse" : manual ? prepareLabel : "Générer";
}

async function loadComposerModels(preferredModel = "") {
  const provider = $("provider-picker").value;
  if (!eligibleProviders(shell.account).includes(provider)) return;
  const attempt = ++shell.loadingModels;
  const picker = $("model-picker");
  const selected = preferredModel || (shell.composerProvider === provider ? picker.value : "");
  shell.composerProvider = provider;
  shell.composerModelsReady = false;
  $("composer-model-retry").hidden = true;
  composerControls();
  const details = modelProviders[provider];
  status("composer-intro", `Brief Studio récupère les observations, puis prépare le brief avec ${details.name}.`);
  const billing = provider === "chatgpt" ? "" : " La facturation dépend de ton compte API.";
  $("note-privacy").textContent = `Les observations, la note et les extraits de sources retenus sont transmis à ${details.operator}. La note figure dans l’export. La génération utilise ${details.usage}.` + billing;
  const current = () => $("composer").open && attempt === shell.loadingModels;
  status("composer-status", "Chargement des modèles…");
  try {
    const choices = await modelChoices(provider);
    if (!current()) return;
    const present = fillModels(picker, choices, selected, Boolean(preferredModel));
    shell.composerModelsReady = true;
    composerControls();
    if (preferredModel && !present) status("composer-status", "Le dernier modèle est indisponible. Choisis un autre modèle.", "error");
    else status("composer-status");
  } catch (error) {
    if (current()) {
      await showComposerError(error, provider, attempt);
      if (current() && eligibleProviders(shell.account).includes(provider)) {
        $("composer-model-retry").textContent = "Recharger les modèles";
        $("composer-model-retry").hidden = false;
      }
    }
  }
}

async function showComposerError(error, provider, attempt = shell.loadingModels) {
  if (error.status === 401 && provider === "chatgpt" && !shell.marketRecap) {
    try {
      const state = await api("/api/state");
      if (!$("composer").open || attempt !== shell.loadingModels) return;
      syncAccount(state);
      if (!state.connected) {
        const available = eligibleProviders(state);
        shell.composerModelsReady = false;
        fillComposerProviders(available, "chatgpt");
        $("needs-account").hidden = false;
        $("composer-signin").hidden = false;
        composerControls();
      }
    } catch {
      // Keep the original error if the local browser session also expired.
    }
  }
  if ($("composer").open && attempt === shell.loadingModels) status("composer-status", errorMessage(error), "error");
}

async function generate(event) {
  event.preventDefault();
  if (shell.generating || shell.quickGenerating || manualBusy) return;
  const marketRecap = shell.marketRecap;
  const manual = isManualMode();
  const provider = marketRecap ? "chatgpt" : $("provider-picker").value;
  const model = marketRecap ? "" : $("model-picker").value;
  const note = $("note").value.trim();
  const sourceURL = $("source-url").value.trim();
  const gexMode = $("gex-mode").value;
  if (!marketRecap && !manual && (!shell.composerModelsReady || !model || !eligibleProviders(shell.account).includes(provider))) {
    status("composer-status", "Choisis un fournisseur et un modèle disponibles.", "error");
    return;
  }
  if (textBytes.encode(note).length > 4000) {
    $("composer-options").open = true;
    status("composer-status", "Raccourcis la note avant de générer.", "error");
    $("note").focus();
    return;
  }
  if (sourceURL && (!note || !validHTTPS(sourceURL))) {
    $("composer-options").open = true;
    status("composer-status", "Ajoute une note et un lien HTTPS valide pour citer cette source.", "error");
    $(note ? "source-url" : "note").focus();
    return;
  }
  if (manual) {
    await prepareManual({ note, sourceURL, gexMode });
    return;
  }
  const controls = $("generator").querySelectorAll("button:enabled, select:enabled, input:enabled, textarea:enabled");
  for (const control of controls) control.disabled = true;
  shell.generating = true;
  renderQuickGeneration();
  $("generator").setAttribute("aria-busy", "true");
  status("composer-status", marketRecap ? "Préparation de la synthèse…" : "Collecte des données et rédaction du brief…");
  try {
    await requestGeneration({ provider, model, note, sourceURL, gexMode, marketRecap });
  } catch (error) {
    if (marketRecap && error?.status === 409) await refreshComposer(errorMessage(error));
    else await showComposerError(error, provider);
    if (gexMode === "with" && error?.status === 422) {
      $("composer-options").open = true;
      void refreshMarketSnapshot().catch(() => {});
    }
  } finally {
    shell.generating = false;
    $("generator").removeAttribute("aria-busy");
    for (const control of controls) control.disabled = false;
    composerControls();
    renderQuickGeneration();
  }
}

async function requestGeneration(input) {
  await showSavedBrief(await api("/api/generate", "POST", input));
}

async function showSavedBrief(result) {
  ++shell.loadingBrief;
  ownBrief(result?.id, result?.document);
  quickConnectionIssue = "";
  setLibraryOpen(false);
  $("note").value = "";
  $("source-url").value = "";
  resetManualDraft();
  if ($("composer").open) $("composer").close();
  if (!document.querySelector("dialog[open]")) focusBrief();
  status("notice", result.document.marketClosed ? "Synthèse enregistrée." : "Brief enregistré.");
  const finishGuide = guidedBrief;
  guidedBrief = false;
  const completion = finishGuide ? completeGuide(true) : null;
  try {
    await refreshArchive();
  } catch (error) {
    status("notice", errorMessage(error), "error");
  }
  await completion;
  if (!shell.quickGenerating) void refreshQuickGeneration();
}

function manualControls() {
  for (const id of ["note", "source-url", "gex-mode", "composer-manage",
    "manual-back", "manual-copy", "manual-reply", "manual-import"]) $(id).disabled = manualBusy;
  $("manual-result").setAttribute("aria-busy", String(manualBusy));
  const resumable = Boolean(manualBusy || manualDraft || manualRestartMessage);
  $("composer-title").textContent = manualDraft ? "Brouillon du brief" : "Nouveau brief";
  $("new-button-symbol").hidden = resumable;
  $("new-button-label").textContent = resumable ? "Reprendre le brief" : "Nouveau brief";
  $("welcome-start").textContent = resumable ? "Reprendre le brief" : "Créer un brief";
  composerControls();
  renderQuickGeneration();
}

function resetManualDraft(message = "") {
  ++manualVisit;
  clearTimeout(manualExpiryTimer);
  manualDraft = null;
  manualBusy = false;
  manualRestartMessage = message;
  $("manual-result").hidden = true;
  $("manual-prompt").value = "";
  $("manual-reply").value = "";
  $("manual-expiry").textContent = "";
  status("manual-copy-status");
  manualControls();
}

function restartManualDraft(message) {
  resetManualDraft(message);
  if ($("composer").open) void refreshComposer(message);
}

function expireManualDraftIfNeeded() {
  if (!manualDraft || manualBusy || Date.now() < manualDraft.expiresAt) return false;
  restartManualDraft(manualExpiryMessage);
  return true;
}

function scheduleManualExpiry() {
  const delay = Math.max(0, Math.min(manualDraft.expiresAt - Date.now(), 2_147_483_647));
  manualExpiryTimer = setTimeout(() => {
    if (!expireManualDraftIfNeeded() && manualDraft && !manualBusy) scheduleManualExpiry();
  }, delay);
}

async function prepareManual(input) {
  const visit = ++manualVisit;
  const composerVisit = shell.loadingModels;
  const current = () => visit === manualVisit;
  manualBusy = true;
  manualControls();
  status("composer-status", "Collecte des données et préparation du prompt…");
  try {
    const draft = await api("/api/manual/prepare", "POST", input);
    if (!current()) return;
    const expiry = formatDate(draft?.expiresAt);
    if (!/^[A-Za-z0-9_-]{43}$/.test(draft?.reference || "")
        || typeof draft?.prompt !== "string" || !draft.prompt.trim() || !expiry) {
      throw new Error("Le prompt préparé ne peut pas être affiché.");
    }
    const expiresAt = Date.parse(draft.expiresAt);
    if (expiresAt <= Date.now()) {
      if (input.quick) throw new Error(manualExpiryMessage);
      restartManualDraft(manualExpiryMessage);
      return;
    }
    manualRestartMessage = "";
    manualDraft = { reference: draft.reference, expiresAt, replyStep: false };
    scheduleManualExpiry();
    $("manual-prompt").value = draft.prompt;
    $("manual-expiry").textContent = `Valable jusqu’au ${expiry}. Prépare un nouveau prompt si les observations ont expiré.`;
    $("generator").hidden = true;
    $("composer-cancel-actions").hidden = true;
    $("manual-result").hidden = false;
    status("composer-intro", "Le prompt est prêt à copier dans Claude ou Gemini.");
    status("composer-status");
    if (input.quick && composerVisit === shell.loadingModels && !document.querySelector("dialog[open]")) $("composer").showModal();
    if ($("composer").open) $("manual-prompt").focus();
  } catch (error) {
    if (!current()) return;
    if (input.quick) {
      if ($("composer").open) restartManualDraft(errorMessage(error));
      throw error;
    }
    if (error?.status === 409) {
      restartManualDraft(errorMessage(error));
      return;
    }
    if (!$("composer").open) manualRestartMessage = errorMessage(error);
    status("composer-status", errorMessage(error), "error");
    if (input.gexMode === "with" && error?.status === 422) {
      $("composer-options").open = true;
      void refreshMarketSnapshot().catch(() => {});
    }
  } finally {
    if (current()) {
      manualBusy = false;
      if (!expireManualDraftIfNeeded()) manualControls();
    }
  }
}

function focusManualReplyOnResume() {
  if (!manualDraft) return;
  manualDraft.replyStep = true;
  status("composer-intro", "Colle la réponse JSON complète, puis enregistre le brief.");
}

async function copyManualPrompt() {
  if (!manualDraft || manualBusy || expireManualDraftIfNeeded()) return;
  const visit = manualVisit;
  const prompt = $("manual-prompt");
  try {
    await navigator.clipboard.writeText(prompt.value);
    if (visit === manualVisit) {
      focusManualReplyOnResume();
      status("manual-copy-status", "Prompt copié.");
    }
  } catch {
    if (visit !== manualVisit || !$("composer").open) return;
    prompt.focus();
    prompt.select();
    status("manual-copy-status", "Texte sélectionné. Utilise ⌘C sur Mac ou Ctrl+C sur Windows.");
  }
}

async function finishManual(event) {
  event.preventDefault();
  if (manualBusy || !manualDraft || expireManualDraftIfNeeded()) return;
  const reply = $("manual-reply").value.trim();
  if (!reply || textBytes.encode(reply).length > 4096) {
    status("composer-status", "Colle la réponse JSON seule, dans la limite de 4 Ko.", "error");
    return;
  }
  const visit = ++manualVisit;
  const current = () => visit === manualVisit;
  let retry = false;
  manualBusy = true;
  manualControls();
  status("composer-status", "Vérification de la réponse…");
  try {
    const result = await api("/api/manual/finish", "POST", { reference: manualDraft.reference, reply });
    if (current()) await showSavedBrief(result);
  } catch (error) {
    if (!current()) return;
    if (error?.status === 410) {
      restartManualDraft(manualExpiryMessage);
    } else {
      status("composer-status", error?.status === 422 ? "La réponse est invalide. Colle la réponse JSON seule, puis réessaie." : errorMessage(error), "error");
      retry = true;
    }
  } finally {
    if (current()) {
      manualBusy = false;
      if (!expireManualDraftIfNeeded()) {
        manualControls();
        if (retry && $("composer").open) $("manual-reply").focus();
      }
    }
  }
}

async function rememberAccount() {
  const button = $("account-remember");
  button.disabled = true;
  status("account-status", "Sauvegarde de la connexion…");
  try {
    const state = await api("/api/account/remember", "POST", {});
    syncAccount(state);
    status("account-status", state.remembered ? "Connexion conservée."
      : state.connected ? "Vérifie l’accès au coffre système pour conserver cette session."
        : "Reconnecte ton compte ChatGPT pour continuer.", state.remembered ? "info" : "error");
  } catch (error) {
    status("account-status", errorMessage(error), "error");
  } finally {
    button.disabled = false;
  }
}

async function signOut() {
  const button = $("signout-button");
  button.disabled = true;
  status("account-status", "Déconnexion…");
  let error = null;
  try {
    await api("/api/signout", "POST");
  } catch (failure) {
    error = failure;
  }
  try {
    // The local session may already be cleared even if remote revocation failed.
    syncAccount(await api("/api/state"));
  } catch (failure) {
    error ||= failure;
  } finally {
    status("account-status", error ? errorMessage(error) : "Compte déconnecté.", error ? "error" : "info");
    button.disabled = false;
  }
}

function updatePending() {
  return updateState?.status === "checking" || updateState?.status === "downloading";
}

function updateControls() {
  $("updates-automatic").disabled = updateChanging || updateState?.supported !== true;
  $("updates-check").disabled = updateChanging || updatePending();
}

function showUpdate(next) {
  const messages = {
    idle: "",
    checking: "Recherche d’une nouvelle version…",
    current: "Ta version est à jour.",
    available: "Une nouvelle version est disponible sur GitHub.",
    downloading: "Téléchargement de la nouvelle version…",
    ready: "Mise à jour prête. Ferme le lanceur et ouvre-le de nouveau pour l’appliquer.",
    error: "Impossible de vérifier ou de préparer la mise à jour. Réessaie ou consulte GitHub.",
  };
  if (typeof next?.automatic !== "boolean" || typeof next.supported !== "boolean"
      || typeof next.status !== "string" || !Object.hasOwn(messages, next.status)) {
    throw new Error("L’état de la mise à jour est indisponible.");
  }
  updateState = next;
  const ready = next.status === "ready";
  const footer = $("updates-button");
  footer.dataset.ready = String(ready);
  footer.textContent = ready ? "Mise à jour prête" : "Mises à jour";
  $("updates-automatic").checked = next.supported && next.automatic;
  $("updates-help").textContent = next.supported
    ? "Garde le lanceur ouvert pendant le téléchargement. La nouvelle version démarre à la prochaine ouverture."
    : "Cette installation peut vérifier GitHub. Télécharge et ouvre le ZIP correspondant à ton ordinateur pour changer de version.";

  const link = $("update-link");
  const versionTag = typeof next.tag === "string" && /^v?\d+\.\d+\.\d+$/.test(next.tag) ? next.tag : "";
  const destination = validHTTPS(next.url);
  const matchesTag = versionTag && destination?.origin === "https://github.com"
    && destination.pathname === "/vbmm/brief-studio/releases/tag/" + versionTag && !destination.search && !destination.hash;
  const fallback = next.status === "error" ? "https://github.com/vbmm/brief-studio/releases/latest" : "";
  const href = matchesTag ? destination.href : fallback;
  link.hidden = !href;
  if (href) link.href = href;
  else link.removeAttribute("href");

  let message = messages[next.status];
  if (next.status === "available" && versionTag) message = `Version ${versionTag} disponible sur GitHub.`;
  if (next.status === "error" && typeof next.message === "string") message = next.message.trim().slice(0, 600) || message;
  $("update-alert").hidden = !ready;
  if (ready) {
    const alert = $("update-alert-message");
    const readyMessage = versionTag
      ? `${versionTag} est prête. Ferme puis rouvre Brief Studio pour l’appliquer.` : messages.ready;
    if (alert.textContent !== readyMessage) alert.textContent = readyMessage;
  }
  const kind = next.status === "error" ? "error" : "info";
  if ($("updates-status").textContent !== message || $("updates-status").dataset.kind !== kind) {
    status("updates-status", message, kind);
  }
  updateControls();
}

function queueUpdateRefresh() {
  clearTimeout(updateTimer);
  updateTimer = setTimeout(() => { void refreshUpdate(); }, $("updates").open && updatePending() ? 1500 : 20000);
}

async function refreshUpdate() {
  if (updateChanging) return;
  clearTimeout(updateTimer);
  const reading = ++updateRead;
  try {
    const next = await api("/api/update");
    if (reading === updateRead) showUpdate(next);
  } catch (error) {
    if (reading === updateRead && $("updates").open) status("updates-status", errorMessage(error), "error");
  } finally {
    if (reading === updateRead) queueUpdateRefresh();
  }
}

async function changeUpdate(preference) {
  if (updateChanging) return;
  updateChanging = true;
  ++updateRead;
  clearTimeout(updateTimer);
  updateControls();
  status("updates-status", preference.check ? "Recherche d’une nouvelle version…" : "Enregistrement du réglage…");
  try {
    showUpdate(await api("/api/update", "POST", preference));
  } catch (error) {
    $("updates-automatic").checked = updateState?.supported === true && updateState.automatic;
    status("updates-status", errorMessage(error), "error");
  } finally {
    updateChanging = false;
    updateControls();
    queueUpdateRefresh();
  }
}

function openUpdates() {
  closeGuide();
  $("updates-version").textContent = "Version installée " + (shell.account?.version || "inconnue");
  if (!$("updates").open) $("updates").showModal();
  void refreshUpdate();
}

function showReleaseNews(next) {
  const valid = typeof next?.version === "string" && /^v?\d{1,10}\.\d{1,10}\.\d{1,10}$/.test(next.version)
    && typeof next.unread === "boolean";
  releaseNews = valid ? next : null;
  $("updates-release-news").hidden = !releaseNews;
  $("release-news-alert").hidden = !releaseNews?.unread;
  if (releaseNews?.unread) {
    $("release-news-alert-message").textContent = `Nouveautés de la version ${releaseNews.version.replace(/^v/, "")}.`;
  }
}

function openReleaseNews() {
  if (!releaseNews || $("release-news").open) return;
  $("updates").close();
  if (document.querySelector("dialog[open]")) return;
  const { version, highlights, unread, url } = releaseNews;
  $("release-news-version").textContent = `Version ${version.replace(/^v/, "")}`;
  const items = Array.isArray(highlights) ? highlights.slice(0, 12)
    .filter((item) => typeof item === "string" && item.trim()).map((item) => node("li", item.slice(0, 300))) : [];
  $("release-news-highlights").replaceChildren(...items);
  $("release-news-highlights").hidden = !items.length;

  const path = "/vbmm/brief-studio/releases";
  const destination = validHTTPS(url);
  const trusted = destination?.origin === "https://github.com" && !destination.search && !destination.hash
    && (destination.pathname === path || destination.pathname === `${path}/tag/v${version.replace(/^v/, "")}`);
  $("release-news-link").href = trusted ? destination.href : "https://github.com" + path;
  $("release-news-seen").textContent = unread ? "Compris" : "Fermer";
  status("release-news-status");
  $("release-news").showModal();
  $("release-news-title").focus();
}

async function acknowledgeReleaseNews() {
  if (releaseNewsSaving) return;
  if (!releaseNews?.unread) {
    $("release-news").close();
    return;
  }
  releaseNewsSaving = true;
  $("release-news-seen").disabled = true;
  status("release-news-status", "Enregistrement…");
  try {
    await api("/api/release-notes/seen", "POST", { version: releaseNews.version });
    $("release-news").close();
    if (document.activeElement === $("release-news-open")) $("brief").focus({ preventScroll: true });
    showReleaseNews({ ...releaseNews, unread: false });
  } catch (error) {
    status("release-news-status", errorMessage(error), "error");
  } finally {
    releaseNewsSaving = false;
    $("release-news-seen").disabled = false;
  }
}

function readSourceSettings(state, provider) {
  const value = state?.[provider];
  if (!value || typeof value.configured !== "boolean" || typeof value.persistent !== "boolean"
      || typeof value.target !== "string" || value.target.length > 256) {
    throw new Error("Les réglages de cette source ne peuvent pas être affichés.");
  }
  const saved = { configured: value.configured, persistent: value.persistent, target: value.target,
    vaultAvailable: value.vaultAvailable === true,
    removable: value.removable === true,
    storageWarning: typeof value.storageWarning === "string" ? value.storageWarning.trim().slice(0, 600) : "" };
  if (provider === "x") saved.birdAvailable = value.birdAvailable === true;
  const snapshot = value.snapshot;
  if (snapshot != null) {
    if (!Number.isSafeInteger(snapshot.count) || snapshot.count < 0 || typeof snapshot.stale !== "boolean") {
      throw new Error("L’état du fichier source ne peut pas être affiché.");
    }
    saved.snapshot = snapshot;
  }
  return saved;
}

function sourceChanged(provider) {
  const saved = sourceSettings[provider];
  return saved && ($(`${provider}-target`).value.trim() !== saved.target
    || $(`${provider}-persistent`).checked !== saved.persistent || !!$(`${provider}-token`).value.trim());
}

function sourceControls(provider) {
  const saved = sourceSettings[provider];
  const busy = busySources.has(provider);
  const dirty = sourceChanged(provider);
  const snapshot = saved?.snapshot;
  for (const field of ["target", "token"]) $(`${provider}-${field}`).disabled = busy;
  if (provider === "discord") {
    for (const id of ["discord-use-public-analysis", "discord-keep-target", "discord-replace-target"]) $(id).disabled = busy;
  } else {
    $("x-add-deitaone").disabled = busy;
  }
  $(`${provider}-persistent`).disabled = busy || !saved?.vaultAvailable;
  $(`${provider}-save`).disabled = busy;
  $(`${provider}-test`).disabled = busy || Boolean(snapshot) || !saved?.configured || dirty;
  $(`${provider}-remove`).disabled = busy;
  const hint = $(`${provider}-action-hint`);
  hint.textContent = snapshot
    ? provider === "x" ? "Retire le fichier X pour tester l’API X." : "Retire le fichier Discord pour tester le bot."
    : saved?.configured ? "Enregistre tes modifications avant de tester." : "Enregistre la source avant de la tester.";
  hint.hidden = busy || (!snapshot && saved?.configured && !dirty);
  $(`${provider}-snapshot-pick`).disabled = busy;
  $(`${provider}-snapshot-remove`).disabled = busy;
  $(`source-${provider}`).setAttribute("aria-busy", String(busy));
  $("sources-close").disabled = busySources.size > 0;
  $("x-bird-refresh").disabled = busySources.size > 0;
}

function showSourceSettings(provider, saved) {
  sourceSettings[provider] = saved;
  status(`${provider}-shortcut-status`);
  if (provider === "discord") $("discord-shortcut-confirm").hidden = true;
  $(`${provider}-target`).value = saved.target;
  $(`${provider}-persistent`).checked = saved.persistent;
  $(`${provider}-token`).value = "";
  $(`${provider}-token-hint`).textContent = saved.configured
    ? "Laisse ce champ vide pour garder le jeton actuel."
    : "Le jeton reste en mémoire jusqu’à la fermeture du lanceur par défaut.";
  const warning = saved.storageWarning || (!saved.vaultAvailable ? "Coffre système indisponible. Le jeton peut être utilisé pour ce lancement." : "");
  status(`${provider}-storage-warning`, warning);
  sourceIndicator(provider, saved);
  $(`${provider}-remove`).hidden = !saved.configured && !saved.removable;
  showSourceSnapshot(provider, saved);
  sourceControls(provider);
}

function fillSourceTarget(provider, value, message) {
  const target = $(`${provider}-target`);
  target.value = value;
  target.dispatchEvent(new Event("input", { bubbles: true }));
  status(`${provider}-shortcut-status`, message);
  target.focus();
}

function useDiscordPublicAnalysis(replace = false) {
  const saved = sourceSettings.discord;
  const confirmation = $("discord-shortcut-confirm");
  if (!saved || busySources.has("discord") || (replace && confirmation.hidden)) return;

  $("source-discord-setup").open = true;
  const target = $("discord-target");
  const url = $("discord-public-analysis-link").href;
  if (target.value.trim() === url) {
    status("discord-shortcut-status", saved.target === url ? "Ce salon est déjà enregistré."
      : "Lien du salon prêt. Clique sur Enregistrer pour l’appliquer.");
    target.focus();
    return;
  }
  if (!replace && target.value.trim()) {
    status("discord-shortcut-status");
    confirmation.hidden = false;
    $("discord-keep-target").focus();
    return;
  }
  fillSourceTarget("discord", url, "Lien du salon prêt. Clique sur Enregistrer pour l’appliquer.");
}

function addDeitaone() {
  if (!sourceSettings.x || busySources.has("x")) return;
  $("source-x-setup").open = true;
  const target = $("x-target");
  const accounts = target.value.trim() ? target.value.split(",").map(part => part.trim()) : [];
  if (accounts.some(account => !/^@?[A-Za-z0-9_]{1,15}$/.test(account))) {
    status("x-shortcut-status", "Corrige la liste. Sépare les noms de compte par des virgules.", "error");
    target.focus();
    return;
  }

  const handles = new Map();
  for (const account of accounts) {
    const key = account.replace(/^@/, "").toLowerCase();
    if (!handles.has(key)) handles.set(key, account);
  }
  const alreadyPresent = handles.has("deitaone");
  if (handles.size > 5 || (handles.size === 5 && !alreadyPresent)) {
    const advice = alreadyPresent ? "Ramène la liste à cinq comptes." : "Ramène la liste à quatre comptes pour ajouter @Deitaone.";
    status("x-shortcut-status", "Cinq comptes maximum. " + advice, "error");
    target.focus();
    return;
  }
  if (alreadyPresent && handles.size === accounts.length) {
    status("x-shortcut-status", "@Deitaone figure déjà dans la liste.");
    target.focus();
    return;
  }
  if (!alreadyPresent) handles.set("deitaone", "@Deitaone");
  const change = alreadyPresent ? "Doublons retirés." : "@Deitaone ajouté à la liste.";
  fillSourceTarget("x", Array.from(handles.values()).join(", "), change + " Clique sur Enregistrer pour l’appliquer.");
}

function sourceIndicator(provider, saved) {
  const indicator = $(`${provider}-state`);
  const snapshot = saved.snapshot;
  indicator.dataset.active = String(snapshot ? !snapshot.stale : saved.configured);
  const connector = provider === "discord" ? "Bot Discord" : "API X";
  indicator.textContent = snapshot ? (snapshot.stale ? "Fichier périmé" : "Fichier récent")
    : !saved.configured ? "Non configuré"
    : `${connector} · ${saved.persistent ? "coffre système" : "pour cette session"}`;
}

function showSourceSnapshot(provider, saved) {
  const { snapshot, birdAvailable } = saved;
  if (provider === "x") {
    $("x-bird-refresh").hidden = !birdAvailable;
    $("x-bird-help").hidden = !birdAvailable;
    $("x-bird-unavailable").hidden = birdAvailable;
  }
  const summary = $(`${provider}-snapshot-summary`);
  summary.hidden = !snapshot;
  $(`${provider}-snapshot-remove`).hidden = !snapshot;
  if (!snapshot) {
    summary.textContent = "";
    return;
  }
  const noun = provider === "discord" ? "message" : "publication";
  const count = `${snapshot.count} ${noun}${snapshot.count === 1 ? "" : "s"}`;
  const date = formatDate(snapshot.latest) || formatDate(snapshot.observedAt);
  summary.dataset.stale = String(snapshot.stale);
  summary.textContent = `${snapshot.stale ? "Fichier périmé" : "Fichier récent"} · ${count}${date ? " · " + date : ""}. Prioritaire jusqu’à son retrait.`;
}

function readMarketSnapshot(response) {
  const snapshot = response?.snapshot;
  if (snapshot === null) return null;
  const gamma = snapshot?.gamma ?? [];
  const levels = snapshot?.levels ?? [];
  const validCoverage = (value) => Array.isArray(value) && value.length <= 2
    && value.every((symbol) => symbol === "NQ" || symbol === "ES");
  if (!snapshot || typeof snapshot.source !== "string" || !snapshot.source.trim()
      || !formatDate(snapshot.observedAt) || typeof snapshot.fresh !== "boolean"
      || !validCoverage(gamma) || !validCoverage(levels)) {
    throw new Error("L’état du fichier de marché ne peut pas être affiché.");
  }
  return { source: snapshot.source, observedAt: snapshot.observedAt, fresh: snapshot.fresh, gamma, levels };
}

function showGexCoverage() {
  const fresh = marketSnapshot?.fresh;
  const mode = $("gex-mode").value;
  const gamma = fresh ? marketSnapshot.gamma : [];
  const levels = fresh ? marketSnapshot.levels : [];
  const guidance = levels.length
    ? `Niveaux importés disponibles pour ${levels.join(" et ")}.`
    : "Les niveaux futures importés sont utilisables quel que soit le mode GEX.";
  let message = guidance;
  if (mode === "public") {
    message = "Le relevé FlashAlpha différé s’affiche dans Brief Studio quand il est disponible.";
    if (levels.length) message += " " + guidance;
  } else if (mode === "with" && gamma.length > 0) {
    const missing = ["NQ", "ES"].filter((symbol) => !gamma.includes(symbol));
    const coverage = missing.length ? `GEX pour ${gamma[0]} seulement. ` : "GEX disponible pour NQ et ES. ";
    message = coverage + guidance;
  } else if (mode === "with") {
    message = marketSnapshot === undefined ? "La disponibilité du GEX sera vérifiée avant la génération."
      : "Aucun GEX récent. Importe un fichier dans Sources ou sélectionne Sans GEX.";
  }
  $("gex-coverage").textContent = message;
}

function scheduleDate(value, timeZone) {
  if (!timeZone) return formatDate(value);
  try {
    const date = new Date(value);
    if (typeof value !== "string" || Number.isNaN(date.getTime())) return "";
    const moment = new Intl.DateTimeFormat("fr-FR", {
      dateStyle: "long", timeStyle: "short", timeZone,
    }).format(date);
    return `${moment} (${timeZone})`;
  } catch {
    return formatDate(value);
  }
}

function readSchedule(value) {
  const config = value?.config;
  if (!config || typeof config.enabled !== "boolean" || typeof config.time !== "string"
      || typeof config.timeZone !== "string" || typeof config.weekdaysOnly !== "boolean"
      || typeof config.model !== "string" || !["", "without", "with", "public"].includes(config.gexMode)
      || typeof value.canEnable !== "boolean" || typeof value.needsConsent !== "boolean") {
    throw new Error("L’état de la planification ne peut pas être affiché.");
  }
  const provider = config.provider || "";
  if (provider && !modelProviderIDs.includes(provider)) throw new Error("Fournisseur de planification non reconnu.");
  const available = Array.isArray(value.availableProviders)
    ? modelProviderIDs.filter((id) => value.availableProviders.includes(id))
    : value.canEnable ? ["chatgpt"] : [];
  return { config: { ...config, provider }, available, canEnable: value.canEnable,
    needsConsent: value.needsConsent, next: value.next, last: value.last };
}

function scheduleControls() {
  const available = scheduleState?.canEnable === true;
  $("schedule-form").hidden = !available;
  $("schedule-fields").disabled = scheduleSaving;
  $("schedule-provider").disabled = scheduleLoadingCatalog;
  $("schedule-model").disabled = scheduleSaving || !scheduleModelsReady;
  $("schedule-save").hidden = !available;
  $("schedule-save").disabled = scheduleSaving || !scheduleModelsReady;
  $("schedule-pause").hidden = !scheduleState?.config.enabled;
  $("schedule-pause").disabled = scheduleSaving;
  $("schedule-close").disabled = scheduleSaving;
  $("schedule").setAttribute("aria-busy", String(scheduleSaving));
}

function showScheduleConsent() {
  const details = modelProviders[$("schedule-provider").value];
  const usage = details ? " avec " + details.usage : " avec le fournisseur choisi";
  const operator = details ? details.operator : "ce fournisseur";
  $("schedule-consent-description").textContent = `J’autorise la génération récurrente${usage} et l’envoi des observations et des extraits retenus à ${operator}. Les API configurées, y compris X, peuvent entraîner des frais.`;
}

function showSchedule(next) {
  scheduleState = next;
  const { config, canEnable, needsConsent, last } = next;
  $("schedule-summary").hidden = false;
  $("schedule-state").textContent = config.enabled
    ? needsConsent ? "Planification suspendue. Autorisation à renouveler."
      : "Planification active · " + modelProviders[config.provider || "chatgpt"].name
    : "Planification en pause";
  if (!canEnable) $("schedule-state").textContent += " · Configure un fournisseur dans Connexions IA.";
  const nextDate = scheduleDate(next.next, config.timeZone);
  $("schedule-next").textContent = nextDate ? `Prochain brief · ${nextDate}` : "";
  $("schedule-next").hidden = !nextDate;
  const lastDate = scheduleDate(last?.at, config.timeZone);
  const labels = {
    running: "En cours", success: "Brief enregistré", failed: "Échec", blocked: "Bloqué",
    interrupted: "Interrompu", cancelled: "Annulé", missed: "Horaire manqué",
  };
  const outcome = Object.hasOwn(labels, last?.status) ? labels[last.status] : "";
  const message = typeof last?.message === "string" ? last.message.trim().slice(0, 600) : "";
  $("schedule-last").textContent = lastDate
    ? ["Dernière tentative", lastDate, outcome, message].filter(Boolean).join(" · ") : "";
  $("schedule-last").hidden = !lastDate;
  scheduleBriefId = typeof last?.briefId === "string" && /^[a-f0-9]{32}$/.test(last.briefId) ? last.briefId : "";
  $("schedule-last-brief").hidden = !scheduleBriefId;
  $("schedule-time").value = config.time || "13:30";
  $("schedule-zone").value = config.timeZone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  $("schedule-days").value = config.weekdaysOnly ? "weekdays" : "daily";
  $("schedule-gex").value = config.gexMode || "without";
  $("schedule-consent").checked = false;
  const picker = $("schedule-provider");
  const fallback = next.available.includes(picker.value) ? picker.value : next.available[0];
  const selected = config.provider || (config.enabled || config.model ? "chatgpt" : fallback);
  if (selected !== picker.value) scheduleModelsReady = false;
  fillProviders(picker, next.available, selected);
  if (scheduleModelsReady && config.model) $("schedule-model").value = config.model;
  showScheduleConsent();
  scheduleControls();
}

async function openSchedule() {
  closeGuide();
  const visit = ++scheduleVisit;
  const dialog = $("schedule");
  scheduleState = undefined;
  scheduleModelsReady = false;
  scheduleLoadingCatalog = false;
  $("schedule-model-retry").hidden = true;
  scheduleBriefId = "";
  $("schedule-summary").hidden = true;
  $("schedule-consent").checked = false;
  scheduleControls();
  status("schedule-status", "Chargement de la planification…");
  dialog.showModal();
  let current;
  try {
    current = readSchedule(await api("/api/schedule"));
    if (!dialog.open || visit !== scheduleVisit) return;
    showSchedule(current);
    if (!current.canEnable) {
      status("schedule-status");
      return;
    }
    await loadScheduleModels();
  } catch (error) {
    if (dialog.open && visit === scheduleVisit && !scheduleSaving && current === scheduleState) {
      status("schedule-status", errorMessage(error), "error");
    }
  }
}

async function loadScheduleModels() {
  if (scheduleLoadingCatalog) return;
  const provider = $("schedule-provider").value;
  const attempt = ++scheduleModelRead;
  const visit = scheduleVisit;
  const config = scheduleState?.config;
  const current = () => $("schedule").open && visit === scheduleVisit && attempt === scheduleModelRead
    && provider === $("schedule-provider").value;
  scheduleModelsReady = false;
  $("schedule-model-retry").hidden = true;
  $("schedule-consent").checked = false;
  $("schedule-model").replaceChildren();
  showScheduleConsent();
  scheduleControls();
  if (!scheduleState?.available.includes(provider)) {
    status("schedule-status", "Choisis un fournisseur connecté pour réactiver ce programme.");
    return;
  }
  scheduleLoadingCatalog = true;
  scheduleControls();
  status("schedule-status", "Chargement des modèles…");
  try {
    const choices = await modelChoices(provider);
    if (!current()) return;
    const model = provider === (config.provider || "chatgpt") ? config.model : "";
    const present = fillModels($("schedule-model"), choices, model, true);
    scheduleModelsReady = true;
    scheduleControls();
    if (!scheduleSaving && config === scheduleState.config) {
      status("schedule-status", model && !present
        ? "Le modèle enregistré est indisponible. Choisis un modèle pour réactiver ce programme." : "", model && !present ? "error" : "info");
    }
  } catch (error) {
    if (current() && !scheduleSaving && config === scheduleState.config) {
      status("schedule-status", errorMessage(error), "error");
      $("schedule-model-retry").hidden = false;
    }
  } finally {
    if (current()) {
      scheduleLoadingCatalog = false;
      scheduleControls();
    }
  }
}

async function changeSchedule(enabled) {
  if (scheduleSaving || !scheduleState || (enabled && (!scheduleState.canEnable || !scheduleModelsReady))) return;
  const body = { enabled };
  if (enabled) {
    body.time = $("schedule-time").value;
    body.timeZone = $("schedule-zone").value.trim();
    body.weekdaysOnly = $("schedule-days").value === "weekdays";
    body.provider = $("schedule-provider").value;
    body.model = $("schedule-model").value;
    body.gexMode = $("schedule-gex").value;
    body.consent = $("schedule-consent").checked;
    if (!body.consent) {
      status("schedule-status", "Coche l’autorisation de génération récurrente pour activer ce programme.", "error");
      return;
    }
    if (!/^([01][0-9]|2[0-3]):[0-5][0-9]$/.test(body.time) || !body.model || !body.timeZone
        || !scheduleState.available.includes(body.provider)) {
      status("schedule-status", "Choisis une heure, un fuseau horaire, un fournisseur et un modèle.", "error");
      return;
    }
    $("schedule-consent").checked = false;
  }
  const visit = scheduleVisit;
  scheduleSaving = true;
  scheduleControls();
  status("schedule-status", enabled ? "Activation…" : "Mise en pause…");
  try {
    const current = readSchedule(await api("/api/schedule", "POST", body));
    if (!$("schedule").open || visit !== scheduleVisit) return;
    showSchedule(current);
    status("schedule-status", enabled ? "Programme enregistré." : "Planification mise en pause.");
  } catch (error) {
    if ($("schedule").open && visit === scheduleVisit) status("schedule-status", errorMessage(error), "error");
  } finally {
    scheduleSaving = false;
    scheduleControls();
  }
}

function marketControls() {
  const busy = busySources.has("market");
  $("market-import").disabled = busy;
  $("market-remove").disabled = busy;
  $("market-test-public").disabled = busySources.has("market-public");
  $("source-market").setAttribute("aria-busy", String(busy));
  $("sources-close").disabled = busySources.size > 0;
  $("x-bird-refresh").disabled = busySources.size > 0;
}

function showMarketSnapshot(snapshot) {
  marketSnapshot = snapshot;
  const indicator = $("market-state");
  indicator.dataset.active = String(snapshot?.fresh === true);
  indicator.textContent = !snapshot ? "Aucun fichier" : snapshot.fresh ? "Fichier récent" : "Fichier périmé";
  const summary = $("market-summary");
  summary.hidden = !snapshot;
  summary.textContent = snapshot
    ? `${snapshot.source} · ${formatDate(snapshot.observedAt)} · GEX ${snapshot.gamma.join(" / ") || "absent"} · Niveaux ${snapshot.levels.join(" / ") || "absents"}`
    : "";
  summary.dataset.stale = String(snapshot?.fresh === false);
  $("market-import").textContent = snapshot ? "Remplacer le fichier" : "Importer un fichier";
  $("market-remove").hidden = !snapshot;
  showGexCoverage();
}

async function refreshMarketSnapshot() {
  const attempt = ++marketRead;
  try {
    const snapshot = readMarketSnapshot(await api(marketPath));
    if (attempt === marketRead) showMarketSnapshot(snapshot);
  } catch (error) {
    if (attempt === marketRead) throw error;
  }
}

async function changeMarketSnapshot(file) {
  if (busySources.has("market")) return;
  const invalidFile = "Choisis un fichier JSON au format du modèle et de 16 Ko maximum.";
  if (file && (!/\.json$/i.test(file.name) || file.size === 0 || file.size > marketSnapshotLimit)) {
    status("market-status", invalidFile, "error");
    return;
  }
  ++marketRead;
  busySources.add("market");
  marketControls();
  status("market-status", file ? "Importation du fichier…" : "Retrait du fichier…");
  try {
    const body = file ? { action: "import", snapshot: JSON.parse(await file.text()) } : { action: "remove" };
    if (file && (!body.snapshot || Array.isArray(body.snapshot) || typeof body.snapshot !== "object"
        || textBytes.encode(JSON.stringify(body)).length > marketSnapshotLimit)) {
      throw new SyntaxError(invalidFile);
    }
    const snapshot = readMarketSnapshot(await api(marketPath, "POST", body));
    showMarketSnapshot(snapshot);
    void refreshQuickGeneration();
    status("market-status", file ? "Fichier de marché importé." : "Fichier de marché retiré.");
  } catch (error) {
    const message = error instanceof SyntaxError ? invalidFile : errorMessage(error);
    status("market-status", message, "error");
  } finally {
    busySources.delete("market");
    marketControls();
    $("market-import").focus();
  }
}

async function testPublicGex() {
  if (busySources.has("market-public")) return;
  busySources.add("market-public");
  marketControls();
  status("market-public-status", "Vérification du relevé FlashAlpha…");
  try {
    const snapshot = readMarketSnapshot(await api(marketPath + "/public/test", "POST", {}));
    if (!snapshot?.gamma.length) throw new Error("Aucun relevé GEX public trouvé.");
    const date = formatDate(snapshot.observedAt);
    const detail = `${snapshot.source} · ${date} · ${snapshot.gamma.join(" / ")}`;
    status("market-public-status", snapshot.fresh ? detail : `Relevé périmé · ${detail}`, snapshot.fresh ? "info" : "empty");
  } catch (error) {
    status("market-public-status", errorMessage(error), "error");
  } finally {
    busySources.delete("market-public");
    marketControls();
    $("market-test-public").focus();
  }
}

async function openSources() {
  closeGuide();
  const attempt = ++sourceRead;
  const current = () => $("sources").open && attempt === sourceRead;
  $("source-grid").hidden = false;
  $("source-market").hidden = true;
  for (const provider of sourceProviders) {
    $(`source-${provider}`).hidden = true;
    $(`${provider}-token`).value = "";
    $(`${provider}-snapshot-file`).value = "";
    status(`${provider}-status`);
    status(`${provider}-snapshot-status`);
  }
  $("market-file").value = "";
  status("market-status");
  status("market-public-status");
  status("sources-status", "Chargement des sources…");
  $("sources").showModal();
  void refreshMarketSnapshot().catch((error) => {
    if (current()) {
      if (error?.status === 422) {
        // A corrupt stored file can still be removed through the same action.
        showMarketSnapshot(null);
        $("market-state").textContent = "Fichier invalide";
        $("market-remove").hidden = false;
      } else if (marketSnapshot === undefined) {
        $("market-state").textContent = "État indisponible";
      }
      status("market-status", errorMessage(error), "error");
    }
  }).finally(() => {
    if (current()) $("source-market").hidden = false;
  });
  try {
    const state = await api("/api/sources");
    const values = sourceProviders.map((provider) => readSourceSettings(state, provider));
    if (!current()) return;
    sourceProviders.forEach((provider, index) => {
      showSourceSettings(provider, values[index]);
      $(`source-${provider}`).hidden = false;
    });
    status("sources-status");
  } catch (error) {
    if (current()) {
      const message = error?.status === 401
        ? "Session locale expirée. Rouvre Brief Studio depuis le lanceur."
        : "Impossible de charger Discord et X. Ferme cette fenêtre et réessaie.";
      status("sources-status", message, "error");
    }
  }
}

function sourceFailure(error) {
  // Provider diagnostics stay out of the page in case they contain credentials.
  switch (error?.status) {
    case 0: return "Impossible de joindre Brief Studio. Vérifie que le lanceur est ouvert.";
    case 400: return "Vérifie les paramètres saisis et le format du jeton.";
    case 401: return "Jeton refusé : vérifie ou remplace le jeton de la source.";
    case 402: return "Quota ou crédit d’API épuisé chez le fournisseur.";
    case 403: return "Accès refusé : vérifie les permissions du jeton ou du salon.";
    case 409: return error.message === "Une opération est déjà en cours."
      ? "Une autre opération est en cours. Réessaie dans un instant."
      : "Cette source doit être configurée et active avant le test.";
    case 429: return "Limite de requêtes du fournisseur atteinte. Réessaie plus tard.";
    case 504: return "Le fournisseur a mis trop de temps à répondre. Réessaie plus tard.";
    default: return "La source est momentanément indisponible. Réessaie plus tard.";
  }
}

async function saveSource(provider, remove = false) {
  if (!sourceSettings[provider] || busySources.has(provider)) return;
  const tokenField = $(`${provider}-token`);
  const body = remove ? { target: "", token: "", persistent: false, remove: true }
    : { target: $(`${provider}-target`).value.trim(), token: tokenField.value.trim(),
        persistent: sourceSettings[provider].vaultAvailable && $(`${provider}-persistent`).checked };
  if (!remove && !sourceSettings[provider].configured && !body.token) {
    status(`${provider}-status`, "Saisis un jeton pour activer cette source.", "error");
    tokenField.focus();
    return;
  }
  tokenField.value = "";
  busySources.add(provider);
  sourceControls(provider);
  status(`${provider}-status`, remove ? "Déconnexion…" : "Enregistrement…");
  try {
    const updated = await api(`/api/sources/${provider}`, "POST", body);
    showSourceSettings(provider, readSourceSettings(updated, provider));
    status(`${provider}-status`, remove ? "Source déconnectée. Jeton effacé." : "Source enregistrée. Tu peux vérifier l’accès avec Tester.");
  } catch (error) {
    status(`${provider}-status`, sourceFailure(error), "error");
  } finally {
    busySources.delete(provider);
    sourceControls(provider);
    (remove && $(`${provider}-remove`).hidden ? $(`${provider}-target`) : $(`${provider}-save`)).focus();
  }
}

async function testSource(provider) {
  if (!sourceSettings[provider]?.configured || sourceSettings[provider].snapshot
      || busySources.has(provider) || sourceChanged(provider)) return;
  busySources.add(provider);
  sourceControls(provider);
  status(`${provider}-status`, "Vérification de la source enregistrée…");
  try {
    const result = await api(`/api/sources/${provider}/test`, "POST", {});
    if (!Number.isSafeInteger(result?.count) || result.count < 0) throw new Error("Réponse invalide.");
    if (result.count === 0) {
      const hint = provider === "discord" ? " Vérifie l’accès à l’historique du salon si tu attends des messages." : "";
      status(`${provider}-status`, `Aucun contenu récent trouvé.${hint}`, "empty");
      return;
    }
    const kind = provider === "discord"
      ? (result.count === 1 ? "message récent" : "messages récents")
      : (result.count === 1 ? "publication récente" : "publications récentes");
    const latest = formatDate(result.latest);
    status(`${provider}-status`, `Accès vérifié. ${result.count} ${kind}.${latest ? " Dernière observation le " + latest + "." : ""}`);
  } catch (error) {
    status(`${provider}-status`, sourceFailure(error), "error");
  } finally {
    busySources.delete(provider);
    sourceControls(provider);
    $(`${provider}-test`).focus();
  }
}

async function changeSourceSnapshot(provider, { file, useBird = false } = {}) {
  const source = sourceSettings[provider];
  if (!source || busySources.has(provider)) return;
  if (useBird && (provider !== "x" || !source.birdAvailable || busySources.size > 0)) return;
  const statusID = `${provider}-snapshot-status`;
  const label = provider === "discord" ? "Discord" : "X";
  if (file && (!/\.json$/i.test(file.name) || file.size === 0 || file.size > sourceSnapshotLimit)) {
    status(statusID, "Choisis un fichier JSON non vide de 16 Ko maximum.", "error");
    return;
  }
  busySources.add(provider);
  sourceControls(provider);
  status(statusID, useBird ? "Actualisation avec Bird…"
    : file ? `Importation du fichier ${label}…` : `Retrait du fichier ${label}…`);
  try {
    const state = useBird ? await api("/api/sources/x/bird", "POST", {})
      : await api(`/api/sources/${provider}/snapshot`, "POST", file ?? { remove: true });
    const saved = readSourceSettings(state, provider);
    // Updating the snapshot does not overwrite unfinished API edits.
    source.snapshot = saved.snapshot;
    source.birdAvailable = saved.birdAvailable;
    sourceIndicator(provider, source);
    showSourceSnapshot(provider, source);
    status(statusID, useBird ? "Publications X actualisées avec Bird." : file ? `Fichier ${label} importé.`
      : saved.configured ? `Fichier retiré. Le connecteur ${label} est de nouveau actif.` : `Fichier ${label} retiré.`);
  } catch (error) {
    let message = error?.status === 400 || error?.status === 413 || error?.status === 422
      ? `Ce fichier ne correspond pas au format d’import ${label}.`
      : `La modification du fichier ${label} a échoué. Réessaie.`;
    if (useBird) {
      message = error?.status === 409 ? "Une autre opération est en cours. Réessaie dans un instant."
        : error?.status === 503 ? "Connecteur Bird local indisponible. Tu peux importer un fichier JSON."
        : "Bird n’a pas pu actualiser les publications. Vérifie la connexion X du connecteur, puis réessaie.";
    }
    status(statusID, message, "error");
  } finally {
    busySources.delete(provider);
    sourceControls(provider);
    $(useBird && source.birdAvailable ? "x-bird-refresh" : `${provider}-snapshot-pick`).focus();
  }
}

$("sample-button").dataset.id = "sample";
$("sample-button").addEventListener("click", () => { void selectBrief("sample"); });
$("welcome-sample").addEventListener("click", () => { void selectBrief("sample"); });
$("welcome-start").addEventListener("click", () => openComposer());
$("welcome-guide").addEventListener("click", openGuide);
$("history-search").addEventListener("input", renderArchive);
$("archive-toggle").addEventListener("click", () => setLibraryOpen($("archive").dataset.libraryOpen !== "true"));
$("archive").addEventListener("keydown", (event) => {
  if (event.key !== "Escape" || $("archive").dataset.libraryOpen !== "true" || !$("archive-toggle").getClientRects().length) return;
  event.preventDefault();
  setLibraryOpen(false);
  $("archive-toggle").focus();
});
$("guide-button").addEventListener("click", openGuide);
$("guide-close").addEventListener("click", closeGuide);
$("guide-done").addEventListener("click", () => { void completeGuide(); });
$("guide").addEventListener("close", () => {
  if (!$("guide").open) ++guideVisit;
});
$("guide-start").addEventListener("click", () => openComposer({ fromGuide: true }));
$("guide-sample").addEventListener("click", () => {
  closeGuide();
  void selectBrief("sample");
});
$("guide-options").addEventListener("toggle", () => {
  if ($("guide").open && $("guide-options").open) loadGuideKnowledge();
});
$("guide-accounts").addEventListener("click", openAccount);
$("guide-sources").addEventListener("click", () => { void openSources(); });
$("retry-button").addEventListener("click", () => location.reload());
$("new-button").addEventListener("click", () => openComposer());
$("quick-generate").addEventListener("click", () => { void quickGenerate(); });
$("quick-modify").addEventListener("click", modifyQuickGeneration);
$("quick-connect").addEventListener("click", openAccount);
$("composer-dismiss").addEventListener("click", () => $("composer").close());
$("composer-close").addEventListener("click", () => $("composer").close());
$("composer-signin").addEventListener("submit", () => rememberGuidedLogin(guidedBrief));
$("composer").addEventListener("cancel", (event) => {
  if (shell.generating) event.preventDefault();
});
$("composer").addEventListener("close", () => {
  if (!$("composer").open) ++shell.loadingModels;
});
$("generator").addEventListener("submit", (event) => { void generate(event); });
$("generator").addEventListener("invalid", (event) => {
  if ($("composer-options").contains(event.target)) $("composer-options").open = true;
}, true);
$("provider-picker").addEventListener("change", () => {
  manualRestartMessage = "";
  manualControls();
  void selectComposerMode();
});
$("model-picker").addEventListener("change", composerControls);
$("composer-model-retry").addEventListener("click", () => {
  if ($("generator").hidden) void refreshComposer();
  else void loadComposerModels();
});
$("gex-mode").addEventListener("change", showGexCoverage);
$("composer-manage").addEventListener("click", () => {
  returnToComposer = true;
  $("composer").close();
  openAccount();
});
$("manual-result").addEventListener("submit", (event) => { void finishManual(event); });
$("manual-copy").addEventListener("click", () => { void copyManualPrompt(); });
$("manual-reply").addEventListener("focus", focusManualReplyOnResume);
$("manual-result").addEventListener("click", (event) => {
  if (event.target.closest(".manual-actions a")) focusManualReplyOnResume();
});
$("manual-back").addEventListener("click", () => {
  if (!manualBusy) restartManualDraft("Tes réglages sont conservés. Prépare un nouveau prompt.");
});
$("manual-close").addEventListener("click", () => $("composer").close());
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") {
    expireManualDraftIfNeeded();
    if (shell.account) void refreshQuickGeneration();
  }
});
window.addEventListener("pagehide", () => {
  resetManualDraft();
  $("note").value = "";
  $("source-url").value = "";
  if ($("composer").open) $("composer").close();
});
$("account-button").addEventListener("click", openAccount);
$("account-signin").addEventListener("submit", () => rememberGuidedLogin(returnToComposer && guidedBrief));
$("account-close").addEventListener("click", () => $("account").close());
$("account").addEventListener("cancel", (event) => { if (modelKeyBusy) event.preventDefault(); });
$("account").addEventListener("close", () => {
  forgetModelKeys();
  if (returnToComposer && !$("account").open) {
    returnToComposer = false;
    openComposer({ returnFromAccount: true });
  }
});
$("account-remember").addEventListener("click", () => { void rememberAccount(); });
$("signout-button").addEventListener("click", () => { void signOut(); });
for (const provider of apiKeyProviders) {
  $(`model-key-form-${provider}`).addEventListener("submit", (event) => {
    event.preventDefault();
    void changeModelKey(provider);
  });
  $(`model-key-remove-${provider}`).addEventListener("click", () => { void changeModelKey(provider, true); });
}
window.addEventListener("pagehide", forgetModelKeys);
$("updates-button").addEventListener("click", openUpdates);
$("update-alert-open").addEventListener("click", openUpdates);
$("updates-release-news").addEventListener("click", openReleaseNews);
$("release-news-open").addEventListener("click", openReleaseNews);
$("release-news-seen").addEventListener("click", () => { void acknowledgeReleaseNews(); });
$("release-news").addEventListener("cancel", (event) => {
  if (releaseNewsSaving) event.preventDefault();
});
$("updates-close").addEventListener("click", () => $("updates").close());
$("updates-check").addEventListener("click", () => { void changeUpdate({ check: true }); });
$("updates-automatic").addEventListener("change", (event) => { void changeUpdate({ automatic: event.target.checked }); });
$("sources-button").addEventListener("click", () => { void openSources(); });
$("schedule-button").addEventListener("click", () => { void openSchedule(); });
$("schedule-close").addEventListener("click", () => $("schedule").close());
$("schedule").addEventListener("cancel", (event) => { if (scheduleSaving) event.preventDefault(); });
$("schedule-form").addEventListener("submit", (event) => {
  event.preventDefault();
  void changeSchedule(true);
});
$("schedule-provider").addEventListener("change", () => { void loadScheduleModels(); });
$("schedule-model-retry").addEventListener("click", () => { void loadScheduleModels(); });
$("schedule-pause").addEventListener("click", () => { void changeSchedule(false); });
$("schedule-last-brief").addEventListener("click", () => {
  if (!scheduleBriefId || scheduleSaving) return;
  const id = scheduleBriefId;
  $("schedule").close();
  void refreshArchive().catch(() => {});
  void selectBrief(id);
});
if (typeof Intl.supportedValuesOf === "function") {
  $("schedule-zones").replaceChildren(...["UTC", ...Intl.supportedValuesOf("timeZone")].map((zone) => {
    const option = node("option");
    option.value = zone;
    return option;
  }));
}
function forgetSourceTokens() {
  for (const provider of sourceProviders) {
    $(`${provider}-token`).value = "";
    $(`${provider}-snapshot-file`).value = "";
  }
  $("market-file").value = "";
}
$("sources-close").addEventListener("click", () => {
  forgetSourceTokens();
  $("sources").close();
});
$("sources").addEventListener("cancel", (event) => {
  if (busySources.size) event.preventDefault();
  else forgetSourceTokens();
});
window.addEventListener("pagehide", forgetSourceTokens);
$("discord-use-public-analysis").addEventListener("click", () => useDiscordPublicAnalysis());
$("discord-replace-target").addEventListener("click", () => useDiscordPublicAnalysis(true));
$("discord-keep-target").addEventListener("click", () => {
  $("discord-shortcut-confirm").hidden = true;
  $("discord-target").focus();
});
$("x-add-deitaone").addEventListener("click", addDeitaone);
for (const provider of sourceProviders) {
  $(`${provider}-target`).addEventListener("input", () => {
    if (provider === "discord") $("discord-shortcut-confirm").hidden = true;
    status(`${provider}-shortcut-status`);
  });
  $(`source-${provider}`).addEventListener("input", () => {
    sourceControls(provider);
    status(`${provider}-status`);
  });
  $(`source-${provider}`).addEventListener("submit", (event) => {
    event.preventDefault();
    void saveSource(provider);
  });
  $(`${provider}-test`).addEventListener("click", () => { void testSource(provider); });
  $(`${provider}-remove`).addEventListener("click", () => { void saveSource(provider, true); });
  $(`${provider}-snapshot-pick`).addEventListener("click", () => $(`${provider}-snapshot-file`).click());
  $(`${provider}-snapshot-file`).addEventListener("change", (event) => {
    const file = event.target.files[0];
    event.target.value = "";
    if (file) void changeSourceSnapshot(provider, { file });
  });
  $(`${provider}-snapshot-remove`).addEventListener("click", () => { void changeSourceSnapshot(provider); });
}
$("x-bird-refresh").addEventListener("click", () => { void changeSourceSnapshot("x", { useBird: true }); });
$("market-import").addEventListener("click", () => $("market-file").click());
$("market-file").addEventListener("change", (event) => {
  const file = event.target.files[0];
  event.target.value = "";
  if (file) void changeMarketSnapshot(file);
});
$("market-remove").addEventListener("click", () => { void changeMarketSnapshot(); });
$("market-test-public").addEventListener("click", () => { void testPublicGex(); });

void start();
