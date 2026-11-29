import assert from "node:assert/strict";
import {mkdir, readFile, writeFile} from "node:fs/promises";
import {join} from "node:path";
import {pathToFileURL} from "node:url";

const [port, launchFile, stateFile, profile, scratch, out] = process.argv.slice(2);
const url = await readFile(launchFile, "utf-8");
const debuggerURL = `http://127.0.0.1:${port}`;
const pages = await (await fetch(`${debuggerURL}/json/list`)).json();
const page = pages.find(item => item.type === "page" && item.url === "about:blank");
assert.ok(page,"Edge must expose its blank test tab");
const socket = new WebSocket(page.webSocketDebuggerUrl);
await new Promise((resolve, reject) => {
  socket.addEventListener("open", resolve, {once:true});
  socket.addEventListener("error", reject, {once:true});
});

const wait = (millis) => new Promise(resolve => setTimeout(resolve, millis));
const listeners = new Map();
let nextId = 0;
let routingFailure;
const exceptions = [];
function cdp(method, params = {}) {
  const id = ++nextId;
  return new Promise((resolve, reject) => {
    listeners.set(id, response => response.error ? reject(new Error(JSON.stringify(response.error))) : resolve(response.result));
    socket.send(JSON.stringify({id, method, params}));
  });
}
async function evaluate(expression) {
  const result = await cdp("Runtime.evaluate", {expression, returnByValue:true, awaitPromise:true});
  if (result.exceptionDetails) {
    throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
  }
  return result.result.value;
}
async function until(expression) {
  for (let attempt = 0; attempt < 95; attempt++) {
    if (routingFailure) throw routingFailure;
    if (await evaluate(expression).catch(() => false)) return;
    await wait(90);
  }
  const diagnostic = await evaluate(`Array.from(document.querySelectorAll('dialog[open]')).map(x=>x.id).join(',')`).catch(() => "navigation");
  assert.fail(`Attente Chrome: ${expression}\nFenêtres ouvertes: ${diagnostic || "aucune"}\n${exceptions.join("\n")}`);
}
const visible = (id) => `!!document.getElementById(${JSON.stringify(id)})?.getClientRects().length`;
const dialog = (id) => `document.getElementById(${JSON.stringify(id)})?.open === true`;
async function click(id) {
  await until(visible(id) + ` && !document.getElementById(${JSON.stringify(id)}).disabled`);
  await evaluate(`document.getElementById(${JSON.stringify(id)}).click()`);
}
async function value(id, val, event = "input") {
  await evaluate(`(()=>{
    const field = document.getElementById(${JSON.stringify(id)});
    field.value = ${JSON.stringify(val)};
    field.dispatchEvent(new Event(${JSON.stringify(event)}, {bubbles:true}));
  })()`);
}
async function viewport(width, height = 860) {
  const mobile = width <= 430;
  await cdp("Emulation.setDeviceMetricsOverride", {width,height,deviceScaleFactor:1,mobile});
  await cdp("Emulation.setTouchEmulationEnabled", {enabled:mobile});
}
async function screenshot(label) {
  if (!out) return;
  await wait(130);
  const frame = await cdp("Page.captureScreenshot", {format:"png",fromSurface:true});
  await writeFile(join(out, `${label}.png`), Buffer.from(frame.data, "base64"));
}

const state = JSON.parse(await readFile(stateFile, "utf-8"));
const origin = new URL(url).origin;
const recaps = {
  legacy: "a".repeat(32),
  partial: "b".repeat(32),
  recap: "c".repeat(32),
  Claude: "d".repeat(32),
  Gemini: "e".repeat(32),
};
const clock = Date.now();
const dated = ms => new Date(clock + ms).toISOString();
const cutoffDelta = -48 * 60 * 60_000;
const cutoff = dated(cutoffDelta);
const lastSession = dated(cutoffDelta - 24 * 60 * 60_000).slice(0,10);
const upcoming = dated(30 * 60_000);
const later = dated(60 * 60_000);
const nqTime = dated(cutoffDelta + (-5 * 60_000));
const esTime = dated(cutoffDelta + (-3 * 60_000));
const publicSource = {label:"Calendrier test",url:"https://example.com/calendrier-test"};
const calendarPast = {title:"Publication passée du relevé",scheduledAt:dated(cutoffDelta + (-20 * 60_000)),source:publicSource};
const calendarSource = "https://example.com/publication-macro";
const recap = {
  schema:"nq-es-brief/v1",title:"Synthèse de contrôle · NQ et ES",generatedAt:dated(cutoffDelta + (5 * 60_000)),marketClosed:true,
  text:"## Marchés de la séance\n\nLe scénario complet du bulletin de contrôle reste disponible.\n\n## NQ\n\nRepère de la prochaine séance.\n\n## ES\n\nRepère de la prochaine séance.",
  sources:[{label:"Source publique de contrôle",url:"https://example.com/source-publique"}],
  localGex:"__PRIVATE_LOCAL_GEX__",
  context:{
    schema:"brief-studio/context/v1",cutoff,fedAvailable:false,instruments:{
      NQ:{source:{label:"Historique NQ",url:"https://example.com/nq"},quote:{price:21234.25,observedAt:nqTime,status:"last_observation"},rth:{date:lastSession,low:21000,high:21500,close:21300}},
      ES:{source:{label:"Historique ES",url:"https://example.com/es"},quote:{price:6234.5,observedAt:esTime,status:"delayed"},rth:{date:lastSession,low:6200,high:6300,close:6250}},
    },
    calendar:[
      {title:"Publication plus tardive",scheduledAt:later,source:publicSource},
      {title:"Publication déjà passée depuis le relevé",scheduledAt:dated(cutoffDelta + (20 * 60_000)),source:publicSource},
      {...calendarPast,title:"Publication exactement à la coupure",scheduledAt:cutoff},
      {title:"Première publication macro à surveiller",scheduledAt:upcoming,source:{label:"Organisme de contrôle",url:calendarSource}},
      calendarPast,
    ],
    news:[{source:"__PRIVATE_CONTEXT__",url:"https://example.com/prive",publishedAt:dated(cutoffDelta - 60 * 60_000)}],
  },
};
const partial = {...recap,title:"Édition avec données partielles",generatedAt:dated(cutoffDelta + (2 * 60_000)),
  context:{...recap.context,instruments:{NQ:recap.context.instruments.NQ},calendar:[calendarPast]}};
const legacy = {schema:recap.schema,title:"Archive historique de janvier",generatedAt:"2025-01-03T16:00:00Z",text:"## Bulletin historique\n\nCette édition reste lisible avec le nouveau lecteur."};

const fixtures = ["Claude", "Gemini"].map((provider, index) => {
  const input = {
    note:"Préparation " + provider + ", cas de contrôle",
    sourceURL:"https://example.com/note-" + provider.toLowerCase(),
    gexMode:index === 0 ? "without" : "public",
  };
  const newInput = {...input,note:"Nouveau relevé " + provider,gexMode:index === 0 ? "public" : "without"};
  return {
    provider, index, input, newInput,
    reply:JSON.stringify({controle:provider,synthese:"Réponse complète vérifiée à l’enregistrement."},null,2),
    document:{...recap,title:"Brief " + provider + " · enregistrement vérifié",generatedAt:new Date(Date.now()+index).toISOString(),marketClosed:false,
      text:"## NQ\n\nSynthèse enregistrée après reprise.\n\n## ES\n\nRéponse enregistrée du parcours " + provider + "."},
  };
});
let manualCase;
let shouldExpire = false;
let prepareGate;
let expiryDelay = 30 * 60_000;
let draftNumber = 0;
let reference;
let preparation;
const requests = {};
const responseLog = {};

async function persist(id, document) {
  await writeFile(join(profile, "briefs", id + ".json"), JSON.stringify(document));
}
await mkdir(join(profile, "briefs"), {recursive:true});
await Promise.all([persist(recaps.legacy,legacy), persist(recaps.partial,partial), persist(recaps.recap,recap)]);

async function respond(requestId, body, responseCode = 200) {
  await cdp("Fetch.fulfillRequest", {
    requestId, responseCode, responseHeaders:[{name:"Content-Type",value:"application/json; charset=utf-8"}],
    body:Buffer.from(JSON.stringify(body)).toString("base64"),
  });
}

async function route({requestId, request}) {
  const parsed = new URL(request.url);
  if (parsed.protocol === "file:" || parsed.protocol === "data:") return cdp("Fetch.continueRequest", {requestId});
  if (parsed.origin !== origin) return cdp("Fetch.failRequest", {requestId,errorReason:"BlockedByClient"});
  const key = request.method + " " + parsed.pathname;
  requests[key] = (requests[key] || 0) + 1;
  switch (key) {
    case "GET /api/state":
      return respond(requestId, {...state,marketClosed:false});
    case "GET /api/update":
      return respond(requestId, {automatic:false,supported:true,status:"current"});
    case "POST /api/manual/prepare": {
      assert.ok(manualCase);
      const input = ++draftNumber === 1 ? manualCase.input : manualCase.newInput;
      assert.deepEqual(JSON.parse(request.postData),input);
      reference = String.fromCharCode(65 + manualCase.index * 3 + draftNumber).repeat(43);
      preparation = "Prompt fixture " + manualCase.provider + " · référence " + draftNumber;
      if (prepareGate) await prepareGate;
      return respond(requestId, {reference,prompt:preparation,expiresAt:new Date(Date.now()+expiryDelay).toISOString()});
    }
    case "POST /api/manual/finish": {
      const data = JSON.parse(request.postData);
      assert.equal(data.reference,reference);
      const finishes = responseLog[manualCase.provider] ??= [];
      finishes.push(data);
      if (shouldExpire) return respond(requestId, {error:"Le prompt préparé a expiré."}, 410);
      assert.equal(data.reply,manualCase.reply);
      const id = recaps[manualCase.provider];
      await persist(id,manualCase.document);
      return respond(requestId,{id,document:manualCase.document});
    }
    case "POST /api/bootstrap":
      break;
    default:
      if (request.method !== "GET") throw new Error("Action non prévue dans le test: " + key);
  }
  return cdp("Fetch.continueRequest", {requestId});
}

socket.addEventListener("message", ({data}) => {
  const message = JSON.parse(data);
  if (message.method === "Fetch.requestPaused") {
    void route(message.params).catch(async error => {
      routingFailure = error;
      await cdp("Fetch.failRequest",{requestId:message.params.requestId,errorReason:"BlockedByClient"}).catch(() => {});
    });
  }
  if (message.method === "Runtime.exceptionThrown") exceptions.push(message.params.exceptionDetails.exception?.description || message.params.exceptionDetails.text);
  listeners.get(message.id)?.(message);
  listeners.delete(message.id);
});

const by = id => "document.getElementById(" + JSON.stringify(id) + ")";
const includes = (id, text) => by(id) + "?.textContent.includes(" + JSON.stringify(text) + ")";
const filled = (id, text) => by(id) + "?.value === " + JSON.stringify(text);
const query = selector => "document.querySelector(" + JSON.stringify(selector) + ")";
const prepareURL = "POST /api/manual/prepare";
const finishURL = "POST /api/manual/finish";
const calls = key => requests[key] ?? 0;

async function overflow(width) {
  const dims = await evaluate("({scroll:document.documentElement.scrollWidth, width:innerWidth, dialog:Array.from(document.querySelectorAll('dialog[open]'), elm => [elm.scrollWidth,elm.clientWidth])})");
  assert.equal(dims.width,width);
  assert.ok(dims.scroll <= dims.width+2, width + " px : " + JSON.stringify(dims));
  for (const [scroll,client] of dims.dialog) {
    assert.ok(scroll <= client+2, width + " px : " + JSON.stringify(dims));
  }
}

async function archiveEntry(id, title) {
  const selector = "#brief-list button[data-id='" + id + "']";
  const visibleButton = query(selector) + "?.getClientRects().length > 0";
  if (!await evaluate(visibleButton) && await evaluate(visible("archive-toggle"))) await click("archive-toggle");
  await until(visibleButton);
  await evaluate(query(selector) + ".click()");
  await until(includes("brief-title",title));
}

async function setOptions(input) {
  if (!await evaluate(by("composer-options") + ".open")) {
    await evaluate(query("#composer-options summary") + ".click()");
  }
  await until(visible("note"));
  await value("note",input.note);
  await value("source-url",input.sourceURL);
  await value("gex-mode",input.gexMode,"change");
}

async function startManual() {
  await click("new-button");
  await until(dialog("composer") + " && " + visible("generator") + " && " + filled("provider-picker","manual"));
}
try {
  await cdp("Runtime.enable");
  await cdp("Fetch.enable",{patterns:[{urlPattern:"*"}]});
  await cdp("Emulation.setEmulatedMedia",{features:[{name:"prefers-color-scheme",value:"light"}]});
  await viewport(1440);
  await cdp("Page.navigate",{url});
  await until(includes("brief-title",recap.title) + " && " + visible("observations"));
  assert.equal(await evaluate("location.hash"),"");
  assert.match(await evaluate(by("observations")+".textContent"),/L[’']essentiel/i);
  assert.match(await evaluate(by("quick-session")+".textContent"),/marché fermé/i);
  assert.equal(await evaluate("Date.parse("+ by("quick-cutoff") + "?.dateTime)"),Date.parse(cutoff));
  for (const [symbol,price,time,label] of [["NQ","21234,25",nqTime,/dernière|dernier/i],["ES","6234,50",esTime,/différé/i]]) {
    const card = query("#observation-items [data-instrument=" + symbol + "]");
    assert.match((await evaluate(card + ".textContent")).replace(/\s/g,""),new RegExp(price));
    const times = await evaluate("Array.from("+card+".querySelectorAll('time'),e=>Date.parse(e.dateTime))");
    assert.ok(times.includes(Date.parse(time)), symbol + " doit indiquer le timestamp de la cotation.");
    assert.match(await evaluate(card + ".textContent"),label);
    assert.doesNotMatch(await evaluate(card + ".textContent"),/en direct|temps réel/i);
  }
  assert.match(await evaluate(by("quick-calendar")+".textContent"),/Première publication macro à surveiller/);
  assert.doesNotMatch(await evaluate(by("quick-calendar")+".textContent"),/exactement à la coupure|plus tardive|déjà passée/);
  assert.equal(await evaluate("Date.parse("+query("#quick-calendar time") + "?.dateTime)"),Date.parse(upcoming));
  assert.equal(await evaluate(query("#quick-calendar a") + "?.href"),calendarSource);
  assert.equal(await evaluate(by("read-full-brief")+".getAttribute('href')"),"#brief-text");
  await click("read-full-brief");
  await until(includes("brief-text","Le scénario complet du bulletin de contrôle reste disponible."));
  await overflow(1440);

  await archiveEntry(recaps.partial,partial.title);
  assert.match(await evaluate(query("#observation-items [data-instrument=ES]")+".textContent"),/indisponible/i);
  assert.match(await evaluate(by("quick-calendar")+".textContent"),/aucun horaire à venir/i);
  await archiveEntry(recaps.legacy,legacy.title);
  assert.ok(await evaluate(visible("quick-fallback")));
  assert.doesNotMatch(await evaluate(by("observations")+".innerText"),/21234|6234/);
  assert.match(await evaluate(by("brief-text")+".textContent"),/Cette édition reste lisible/);

  await click("sample-button");
  await until(visible("quick-fallback") + " && " + includes("quick-session","données fictives"));
  await archiveEntry(recaps.recap,recap.title);
  await evaluate("scrollTo(0,0)");
  await screenshot("01-essentiel-bureau");
  for (const width of [390,320]) {
    await viewport(width);
    await overflow(width);
    assert.ok(await evaluate(visible("read-full-brief")));
    assert.ok(await evaluate(visible("archive-toggle")));
    await screenshot("02-essentiel-" + width);
  }
  console.log("L’essentiel : prix NQ/ES horodatés, calendrier futur sourcé, données partielles et archive de texte vérifiés. Aucun débordement à 1 440, 390 et 320 px.");

  for (const fixture of fixtures) {
    manualCase = fixture;
    draftNumber = 0;
    shouldExpire = true;
    const beforePrep = calls(prepareURL);
    const beforeFinish = calls(finishURL);
    const width = fixture.index === 0 ? 390 : 320;
    await viewport(width);
    await startManual();
    await setOptions(fixture.input);
    let releasePreparation;
    if (fixture.index === 0) prepareGate = new Promise(resolve => { releasePreparation = resolve; });
    await click("generate-button");
    if (releasePreparation) {
      await until(includes("composer-status","préparation du prompt"));
      await click("composer-close");
      await until("!" + dialog("composer"));
      await until(includes("new-button","Reprendre le brief"));
      await click("new-button");
      await until(dialog("composer") + " && " + includes("composer-status","préparation du prompt"));
      assert.equal(calls(prepareURL),beforePrep+1);
      releasePreparation();
      prepareGate = undefined;
    }
    await until(visible("manual-result") + " && " + filled("manual-prompt","Prompt fixture " + fixture.provider + " · référence 1"));
    const providerLink = fixture.provider === "Claude" ? "https://claude.ai/new" : "https://gemini.google.com/app";
    assert.ok(await evaluate(query("#manual-result a[href='" + providerLink + "'][target='_blank'][rel~='noopener']") + " !== null"));
    const prompt = await evaluate(by("manual-prompt")+".value");
    const expires = await evaluate(by("manual-expiry")+".textContent");
    const firstReference = reference;
    assert.ok(expires.trim());
    const partialReply = '{"extrait":"' + fixture.provider + '…';
    await value("manual-reply",partialReply);
    await click("manual-close");
    await until("!" + dialog("composer"));
    await until(includes("new-button","Reprendre le brief"));
    await click("new-button");
    await until(dialog("composer") + " && " + visible("manual-result") + " && " + filled("manual-prompt",prompt));
    await until("document.activeElement?.id === 'manual-reply'");
    assert.match(await evaluate(by("composer-title")+".textContent"),/Brouillon du brief/);
    assert.match(await evaluate(by("composer-intro")+".textContent"),/Colle la réponse JSON complète/);
    assert.equal(await evaluate(by("manual-reply")+".value"),partialReply);
    assert.equal(await evaluate(by("composer-title")+".textContent"),"Brouillon du brief");
    assert.match(await evaluate(by("composer-intro")+".textContent"),/Colle la réponse JSON complète/);
    assert.equal(await evaluate(by("manual-expiry")+".textContent"),expires);
    assert.equal(calls(prepareURL),beforePrep+1);
    await overflow(width);
    await evaluate(by("manual-import") + ".scrollIntoView({block:'end'})");
    await screenshot("03-reprise-" + fixture.provider.toLowerCase() + "-" + width);

    await click("manual-import");
    await until(visible("generator") + " && /expir/i.test("+by("composer-status")+".textContent)");
    assert.equal(await evaluate(visible("manual-result")),false);
    assert.equal(await evaluate(by("manual-prompt")+".value"),"");
    assert.equal(await evaluate(by("manual-reply")+".value"),"");
    assert.equal(await evaluate(visible("manual-import")),false);
    assert.equal(await evaluate(by("note")+".value"),fixture.input.note);
    assert.equal(await evaluate(by("source-url")+".value"),fixture.input.sourceURL);
    assert.equal(await evaluate(by("gex-mode")+".value"),fixture.input.gexMode);
    assert.equal(calls(finishURL),beforeFinish+1);
    assert.equal(responseLog[fixture.provider][0].reply,partialReply);
    await assert.rejects(readFile(join(profile,"briefs",recaps[fixture.provider] + ".json")), /ENOENT/);

    shouldExpire = false;
    await setOptions(fixture.newInput);
    await click("generate-button");
    await until(visible("manual-result") + " && " + filled("manual-prompt","Prompt fixture " + fixture.provider + " · référence 2"));
    assert.notEqual(reference,firstReference);
    assert.equal(await evaluate(by("manual-reply")+".value"),"");
    await value("manual-reply",fixture.reply);
    await click("manual-import");
    await until(includes("brief-title",fixture.document.title) + " && !" + dialog("composer"));
    await until(includes("brief-text","Réponse enregistrée du parcours " + fixture.provider));
    assert.deepEqual(responseLog[fixture.provider][1],{reference,reply:fixture.reply});
    assert.equal(calls(finishURL),beforeFinish+2);
    assert.equal(calls(prepareURL),beforePrep+2);
    assert.doesNotMatch(await evaluate(by("new-button")+".textContent"),/reprendre/i);
    await startManual();
    assert.equal(await evaluate(by("manual-reply")+".value"),"");
    assert.equal(calls(prepareURL),beforePrep+2);
    await click("composer-close");
    await until("!" + dialog("composer"));
    console.log(fixture.provider + " sans clé : réponse partielle retrouvée à " + width + " px, expiration avec paramètres conservés, puis nouveau prompt et enregistrement exact.");
  }

  const beforeTimerFinish = calls(finishURL);
  expiryDelay = 1800;
  draftNumber = 0;
  await startManual();
  await setOptions(manualCase.input);
  await click("generate-button");
  await until(visible("manual-result"));
  await value("manual-reply",'{"en_cours":');
  await until(visible("generator") + " && /expir/i.test("+by("composer-status")+".textContent)");
  assert.equal(await evaluate(by("manual-reply")+".value"),"");
  assert.equal(await evaluate(by("manual-prompt")+".value"),"");
  assert.equal(await evaluate(by("note")+".value"),manualCase.input.note);
  assert.equal(calls(finishURL),beforeTimerFinish);
  await click("composer-close");
  await until("!" + dialog("composer"));
  console.log("Préparation en cours conservée et minuterie d’expiration locale vérifiée sans requête d’enregistrement.");

  await archiveEntry(recaps.Gemini,fixtures[1].document.title);
  await evaluate("scrollTo(0,0)");
  const light = await evaluate("getComputedStyle(document.body).backgroundColor");
  await cdp("Emulation.setEmulatedMedia",{features:[{name:"prefers-color-scheme",value:"dark"}]});
  await viewport(390);
  await overflow(390);
  assert.notEqual(await evaluate("getComputedStyle(document.body).backgroundColor"),light);
  await screenshot("04-essentiel-sombre");

  const exportHTML = await evaluate("fetch(" + by("export-link") + ".href).then(response=>response.ok ? response.text() : '')");
  const match = exportHTML.match(/<script[^>]+id="embedded-brief"[^>]*>([a-zA-Z0-9+/=]+)<\/script>/);
  assert.ok(match,"Le brief exporté doit être embarqué dans le fichier");
  const exported = JSON.parse(Buffer.from(match[1],"base64").toString("utf-8"));
  assert.equal(exported.title,fixtures[1].document.title);
  assert.equal(exported.text,fixtures[1].document.text);
  assert.ok(!Object.hasOwn(exported,"context") && !Object.hasOwn(exported,"localGex"));
  const htmlPath = join(scratch,"Brief-Hors-Ligne.html");
  await writeFile(htmlPath,exportHTML);
  await cdp("Network.enable");
  await cdp("Network.emulateNetworkConditions",{offline:true,latency:0,downloadThroughput:0,uploadThroughput:0});
  await cdp("Page.navigate",{url:pathToFileURL(htmlPath).href});
  await until("location.protocol === 'file:' && " + includes("title",fixtures[1].document.title));
  assert.equal(await evaluate("navigator.onLine"),false);
  assert.match(await evaluate("document.querySelector('article').textContent"),/Réponse enregistrée du parcours Gemini/);
  await overflow(390);
  await screenshot("05-export-hors-ligne");
  assert.deepEqual(exceptions,[]);
  console.log("Le fichier HTML s’ouvre hors ligne dans Chrome sans le contexte local, avec le texte exact du brief enregistré.");
} finally {
  socket.close();
}
