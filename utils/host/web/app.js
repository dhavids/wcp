// The wcp web page: open a share code or link, and on /<user> sign this
// browser in to list, open and upload that user's files. Everything is
// encrypted and decrypted here; the server only sees ciphertext.
"use strict";

(() => {
  const $ = (id) => document.getElementById(id);
  const encoder = new TextEncoder();
  const NAME_PREFIX = encoder.encode("wcp-name:");
  const MAX_UPLOAD = 100 * 1024 * 1024;
  const PREVIEW_LEN = 25;
  // DOUBLE_MS is the most time between the two clicks of a double click
  // on a row, which copies or downloads its entry
  const DOUBLE_MS = 400;
  // SHOWN_ROWS is how many entries a list shows before its "Show all"
  const SHOWN_ROWS = 3;
  // expanded holds the ids of the lists showing all their entries
  const expanded = new Set();
  // openedButton is the Open button of the entry shown, if any
  let openedButton = null;

  // The user whose page this is, and their login, held in memory only
  // while unlocked
  let pageUser = "";
  let login = null;
  // inboxPair is the inbox key pair, opened once per unlock
  let inboxPair = null;

  function show(view) {
    for (const el of document.querySelectorAll("[data-view]")) el.hidden = el.id !== view;
  }

  function fail(id, message) {
    $(id).textContent = message;
    $(id).hidden = !message;
  }

  function humanSize(n) {
    const units = ["bytes", "KB", "MB", "GB"];
    let i = 0;
    for (; n >= 1024 && i < units.length - 1; i++) n /= 1024;
    return (i ? n.toFixed(1) : n) + " " + units[i];
  }

  function el(tag, props, children) {
    const node = Object.assign(document.createElement(tag), props);
    for (const child of children || []) node.append(child);
    return node;
  }

  // pause lets the page repaint a status line before slow crypto runs
  const pause = () => new Promise((resolve) => setTimeout(resolve, 20));

  // parseShare reads "alice/s4kq9z-key", "s4kq9z-key" style codes and
  // share links (".../alice/s4kq9z#key"), or returns null
  function parseShare(text) {
    text = text.trim();
    let key = "";
    const hash = text.indexOf("#");
    if (hash >= 0) {
      key = text.slice(hash + 1);
      text = text.slice(0, hash);
    }
    const parts = text.replace(/^[a-z]+:\/\//i, "").split("/").filter(Boolean);
    if (parts.length < 2) return null;
    let code = parts[parts.length - 1];
    const dash = code.indexOf("-");
    if (dash >= 0) {
      key = key || code.slice(dash + 1);
      code = code.slice(0, dash);
    }
    return { user: parts[parts.length - 2], code: code.toLowerCase(), key };
  }

  // parseJoin reads a browser sign-in link (".../alice#join=j4kq9z-key")
  // or a join line ("wcp join host/alice/j4kq9z-key"), or returns null
  function parseJoin(text) {
    text = text.trim().replace(/^wcp\s+join\s+/, "");
    let parts;
    const mark = text.indexOf("#join=");
    if (mark >= 0) {
      parts = text.slice(0, mark).replace(/^[a-z]+:\/\//i, "").split("/");
      parts.push(text.slice(mark + 6));
    } else {
      parts = text.replace(/^[a-z]+:\/\//i, "").split("/");
    }
    parts = parts.filter(Boolean);
    if (parts.length < 2) return null;
    const last = parts[parts.length - 1];
    const dash = last.indexOf("-");
    const code = last.slice(0, dash), key = dash > 0 ? last.slice(dash + 1) : "";
    if (!/^j[0-9a-z]{5,6}$/.test(code) || !key) return null;
    return { user: parts[parts.length - 2], code, key };
  }

  // saveBytes hands bytes to the browser as a download called name
  function saveBytes(bytes, name) {
    const url = URL.createObjectURL(new Blob([bytes]));
    el("a", { href: url, download: name }).click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  function offerDownload(bytes, name, text = "Download") {
    const button = el("button", { type: "button", textContent: text });
    button.onclick = () => saveBytes(bytes, name);
    return button;
  }

  // copyText puts text on the clipboard and says whether it worked; plain
  // http pages have no clipboard API, so it falls back to execCommand
  async function copyText(text) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch (err) {
      const area = el("textarea", { value: text });
      area.style.position = "fixed";
      area.style.opacity = "0";
      document.body.append(area);
      area.select();
      const done = document.execCommand("copy");
      area.remove();
      return done;
    }
  }

  // flash shows text on button for a moment, then puts its label back
  function flash(button, text) {
    const label = button.dataset.label || button.textContent;
    button.dataset.label = label;
    button.textContent = text;
    clearTimeout(button.flashTimer);
    button.flashTimer = setTimeout(() => { button.textContent = label; }, 1500);
  }

  function offerCopy(text, className) {
    const button = el("button", { type: "button", className, textContent: "Copy" });
    button.onclick = async () => flash(button,
      await copyText(text) ? "Copied" : "Could not copy");
    return button;
  }

  // classify reads plain as a named file (from its "wcp-name:" first
  // line), text, or else a file called fallbackName
  function classify(plain, fallbackName) {
    const newline = plain.indexOf(10);
    if (newline > 0 && NAME_PREFIX.every((b, i) => plain[i] === b)) {
      return {
        name: new TextDecoder().decode(plain.subarray(NAME_PREFIX.length, newline)),
        bytes: plain.subarray(newline + 1),
      };
    }
    try {
      return { text: new TextDecoder("utf-8", { fatal: true }).decode(plain),
        bytes: plain, name: fallbackName + ".txt" };
    } catch (err) {
      return { name: fallbackName, bytes: plain };
    }
  }

  // render shows an item in box: text with Copy and Download, a file as
  // its size and Download, with its name unless titled already shows it
  function render(box, item, titled) {
    box.replaceChildren();
    if (item.text !== undefined) {
      box.append(el("pre", { textContent: item.text }), el("div",
        { className: "row" }, [offerCopy(item.text),
          offerDownload(item.bytes, item.name, "Download as a file")]));
      return;
    }
    if (!titled) box.append(el("p", { className: "name", textContent: item.name }));
    box.append(el("div", { className: "row file-row" }, [
      offerDownload(item.bytes, item.name),
      el("span", { className: "hint", textContent: humanSize(item.bytes.length) }),
    ]));
  }

  // takeOnDoubleClick makes a double click or double tap on tr (not on
  // its buttons) copy its entry when it is text and, after asking, save
  // it when it is a file, named by nameOf when it carries no name.
  // The load starts on the second click; phones allow the clipboard only
  // inside the click itself, so there a first try may fail and a second
  // double tap copies the text already loaded.
  function takeOnDoubleClick(tr, load, nameOf) {
    let last = null;
    let item = null;
    let ready = null;
    // A second mouse press would select a word
    tr.addEventListener("mousedown", (event) => {
      if (event.detail > 1 && !event.target.closest("button")) event.preventDefault();
    });
    tr.addEventListener("pointerup", async (event) => {
      if (event.button !== 0 || event.target.closest("button")) return;
      const now = { t: event.timeStamp, x: event.clientX, y: event.clientY };
      const second = last && now.t - last.t < DOUBLE_MS &&
        Math.hypot(now.x - last.x, now.y - last.y) < 12;
      last = second ? null : now;
      if (!second) return;
      if (!item) {
        item = load().then((plain) => classify(plain, nameOf()));
        item.then((got) => { ready = got; }, () => {});
      }
      tr.classList.add("taking");
      setTimeout(() => tr.classList.remove("taking"), 300);
      try {
        const got = ready || await item;
        if (got.text === undefined) {
          const saved = await askSave(got.bytes, got.name);
          if (saved) note(tr, saved);
          return;
        }
        note(tr, await copyText(got.text) ? "Copied" :
          "Could not copy, try again");
      } catch (err) {
        item = null;
        note(tr, err.message);
      }
    });
  }

  // askSave saves bytes as name after asking: in a Save as window where
  // the browser has one (Chrome and Edge on https), else after a confirm
  // box. It returns what to show on the row, or "" when cancelled.
  async function askSave(bytes, name) {
    if (window.showSaveFilePicker) {
      try {
        const handle = await window.showSaveFilePicker({ suggestedName: name });
        const file = await handle.createWritable();
        await file.write(bytes);
        await file.close();
        return "Saved";
      } catch (err) {
        if (err.name === "AbortError") return "";
        // Without a fresh click the window may be refused: ask instead
      }
    }
    if (!confirm("Download " + name + " (" + humanSize(bytes.length) + ")?")) return "";
    saveBytes(bytes, name);
    return "Downloading";
  }

  // note shows text at the start of tr's file cell for a moment, ahead
  // of a name the cell may cut short
  function note(tr, text) {
    const cell = tr.querySelector("td.file");
    if (!cell) return;
    cell.querySelector(".taken")?.remove();
    const span = el("span", { className: "taken", textContent: text + " " });
    cell.prepend(span);
    setTimeout(() => span.remove(), 2000);
  }

  // unseal decrypts a fetched body with key; a body wcp did not encrypt
  // (an upload made with -u) comes back as it is
  function unseal(bytes, key) {
    const text = new TextDecoder().decode(bytes).trim();
    if (!text.startsWith("U2FsdGVkX1")) return bytes;
    return WcpCrypto.decrypt(text, key);
  }

  async function request(path, options) {
    options = Object.assign({ headers: {} }, options);
    options.headers.Accept = "text/plain";
    if (login) options.headers.Authorization = "Bearer " + login.token;
    let resp;
    try {
      resp = await fetch(path, options);
    } catch (err) {
      throw new Error("Could not reach the server: " + err.message);
    }
    if (resp.status === 401 && login) {
      signedOut("This browser's sign-in no longer works.");
      throw new Error("Signed out");
    }
    return resp;
  }

  async function postJSON(path, body) {
    return request(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  }

  async function errorText(resp) {
    return (await resp.text()).replace(/^server: /, "").trim() || resp.statusText;
  }


  // Shares

  async function openShare(user, code, key) {
    show("share");
    const status = $("share-status");
    if (!/^s[0-9a-z]{5,6}$/.test(code)) {
      fail("share-error", "Only s codes open here. Open t and p codes on your " +
        "own page, /" + user + ".");
      return;
    }
    if (!key) {
      fail("share-error", "This link has no key (the part after # or -).");
      return;
    }

    status.textContent = "Fetching " + user + "/" + code + "…";
    let bytes;
    let once = false;
    try {
      const resp = await request("/" + encodeURIComponent(user) + "/" + code);
      if (resp.status === 404) throw new Error("No such share. It may have expired.");
      if (resp.status === 410) {
        throw new Error("This link worked for one download, and it has been used.");
      }
      if (!resp.ok) throw new Error(await errorText(resp));
      bytes = new Uint8Array(await resp.arrayBuffer());
      once = resp.headers.get("X-Wcp-Once") === "1";
    } catch (err) {
      status.textContent = "";
      fail("share-error", err.message);
      return;
    }

    status.textContent = "Decrypting…";
    await pause();
    try {
      render($("share-result"), classify(unseal(bytes, key), code), false);
      if (once) {
        $("share-status").textContent = "This link worked once and is now used up: " +
          "save what you need before leaving the page.";
        return;
      }
    } catch (err) {
      fail("share-error",
        "This key does not open the share. Check you copied all of it.");
    }
    status.textContent = "";
  }


  // Signing in

  const storageKey = (user) => "wcp:browser:" + user;

  function signedOut(message) {
    localStorage.removeItem(storageKey(pageUser));
    login = null;
    inboxPair = null;
    showSignin();
    fail("signin-error", message);
  }

  function showSignin() {
    show("signin");
    fail("signin-error", "");
    $("signin-input").focus();
  }

  // join takes a one-time join code, opens its bundle and asks for a PIN
  // to keep the login under
  async function join(code, key) {
    show("signin");
    $("signin-status").textContent = "Opening the sign-in link…";
    let bundle;
    try {
      const resp = await request("/" + encodeURIComponent(pageUser) + "/join/" + code);
      if (resp.status === 404) {
        throw new Error("This link is used up or expired. Run wcp invite --web " +
          "for a new one.");
      }
      if (!resp.ok) throw new Error(await errorText(resp));
      const text = await resp.text();
      await pause();
      bundle = JSON.parse(new TextDecoder().decode(WcpCrypto.decrypt(text, key)));
    } catch (err) {
      $("signin-status").textContent = "";
      fail("signin-error", err.message.startsWith("wrong key") ||
        err.message.startsWith("not encrypted") ?
        "This link does not open. Check you copied all of it." : err.message);
      return;
    }
    $("signin-status").textContent = "";
    if (bundle.user !== pageUser || !bundle.token || !bundle.key) {
      fail("signin-error", "This sign-in link is not valid.");
      return;
    }

    askPin("Choose a PIN for this browser",
      "You'll enter it each time you open this page. Five wrong tries sign " +
      "this browser out.", "Save", async (pin) => {
        login = { token: bundle.token, key: bundle.key };
        try {
          await saveLogin(pin);
        } catch (err) {
          login = null;
          throw err;
        }
        openHome();
      });
  }

  // saveLogin signs this browser in under pin and keeps the login sealed
  // with the secret the server hands back
  async function saveLogin(pin) {
    const resp = await postJSON("/" + encodeURIComponent(pageUser) + "/browser", { pin });
    if (!resp.ok) throw new Error(await errorText(resp));
    const reply = await resp.json();
    const kept = { token: login.token, key: login.key };
    const sealed = WcpCrypto.encrypt(encoder.encode(JSON.stringify(kept)),
      reply.secret + ":" + pin);
    localStorage.setItem(storageKey(pageUser),
      JSON.stringify({ browser: reply.browser, sealed }));
    login.browser = reply.browser;
  }

  // changePin signs this browser in again under a new PIN, then signs
  // out the old sign-in so the old PIN stops working
  function changePin() {
    askPin("Choose a new PIN", "This replaces your old PIN. Reload the page to " +
      "keep the old one.", "Save", async (pin) => {
        const old = login.browser;
        await saveLogin(pin);
        try {
          await postJSON("/" + encodeURIComponent(pageUser) + "/browser/forget",
            { browser: old });
        } catch (err) {
          // The old sign-in is unusable here already; the server drops
          // it later among the oldest
        }
        openHome();
      });
  }

  // unlock asks for the PIN and opens the login this browser keeps
  function unlock(saved) {
    askPin("Enter your PIN", "", "Unlock", async (pin) => {
      const resp = await postJSON("/" + encodeURIComponent(pageUser) +
        "/browser/unlock", { browser: saved.browser, pin });
      if (resp.status === 403) {
        const { left } = await resp.json();
        throw new Error("Wrong PIN. " + left + (left === 1 ? " try" : " tries") +
          " left before this browser is signed out.");
      }
      if (resp.status === 404) {
        signedOut("This browser was signed out. Sign it in again with " +
          "wcp invite --web.");
        return;
      }
      if (!resp.ok) throw new Error(await errorText(resp));
      const { secret } = await resp.json();
      const plain = WcpCrypto.decrypt(saved.sealed, secret + ":" + pin);
      login = JSON.parse(new TextDecoder().decode(plain));
      login.browser = saved.browser;
      openHome();
    });
    $("pin-other").hidden = false;
  }

  function askPin(title, hint, button, onPin) {
    show("pin");
    $("pin-title").textContent = title;
    $("pin-hint").textContent = hint;
    $("pin-button").textContent = button;
    $("pin-other").hidden = true;
    $("pin-input").value = "";
    $("pin-input").focus();
    $("pin-form").onsubmit = async (event) => {
      event.preventDefault();
      const pin = $("pin-input").value;
      if (pin.length < 4) {
        fail("pin-error", "A PIN is at least 4 characters.");
        return;
      }
      fail("pin-error", "");
      $("pin-status").textContent = "Checking…";
      await pause();
      try {
        await onPin(pin);
      } catch (err) {
        $("pin-input").value = "";
        fail("pin-error", err.message);
      }
      $("pin-status").textContent = "";
    };
  }


  // The user's page

  function openHome() {
    show("home");
    refresh();
  }

  // showRetention puts how long temp codes last, from the server, in
  // the Temporary heading and upload choice; an older server sends none
  function showRetention(days) {
    const span = days > 0 ? " (" + days + "d)" : "";
    $("temp-heading").textContent = "Temporary" + span;
    $("upload-temp").textContent = "Temporary" + span;
  }

  async function refresh() {
    closeViewer();
    fail("list-error", "");
    const base = "/" + encodeURIComponent(pageUser);
    try {
      let days = 0;
      const [temp, perm] = await Promise.all(["temp", "perm"].map(async (kind) => {
        const resp = await request(base + "/check?mode=all&kind=" + kind);
        if (!resp.ok) throw new Error(await errorText(resp));
        if (kind === "temp") days = Number(resp.headers.get("Wcp-Retention-Days"));
        return resp.json();
      }));
      showRetention(days);
      fill($("list-temp"), temp);
      fill($("list-perm"), perm);
      fillBuffer(await bufferRows(base));
      fillInbox(await inboxRows(base));
    } catch (err) {
      fail("list-error", err.message);
    }
  }

  // refreshClicked dims the Refresh link while the lists reload, for at
  // least half a second, so a quick reload still shows it happened
  async function refreshClicked() {
    const button = $("refresh");
    if (button.classList.contains("busy")) return;
    button.classList.add("busy");
    const shown = new Promise((resolve) => setTimeout(resolve, 500));
    await Promise.all([refresh(), shown]);
    button.classList.remove("busy");
  }

  // The inbox: what others posted or sent through an upload link,
  // sealed to the user's inbox key, whose private half the server keeps
  // sealed with the user's key

  // inboxKeys returns the inbox key pair, or null before any is set up
  async function inboxKeys(base) {
    if (inboxPair) return inboxPair;
    const resp = await request(base + "/keys");
    if (resp.status === 404) return null;
    if (!resp.ok) throw new Error(await errorText(resp));
    const keys = await resp.json();
    const opened = WcpCrypto.decrypt(keys.sealed_private, login.key);
    inboxPair = {
      publicKey: fromBase64(keys.public),
      secretKey: fromBase64(new TextDecoder().decode(opened)),
    };
    return inboxPair;
  }

  async function inboxRows(base) {
    const keys = await inboxKeys(base);
    if (!keys) return [];
    const resp = await request(base + "/inbox");
    if (!resp.ok) throw new Error(await errorText(resp));
    const rows = await resp.json();
    for (const row of rows) {
      let label = null;
      try {
        label = WcpBox.open(fromBase64(row.label || ""), keys.publicKey, keys.secretKey);
      } catch (err) {
        // A damaged label leaves just this row unreadable
      }
      const text = label ? new TextDecoder().decode(label) : "";
      const parts = text.split(":");
      row.name = parts.length >= 3 ? parts.slice(2).join(":") : "(unreadable)";
      if (parts[0] === "text") row.name = "\u201c" + row.name + "\u201d";
    }
    return rows;
  }

  // loadInboxItem fetches and opens one inbox item
  async function loadInboxItem(id) {
    const base = "/" + encodeURIComponent(pageUser);
    const resp = await request(base + "/inbox/" + id);
    if (resp.status === 404) throw new Error("This item is gone from your inbox.");
    if (!resp.ok) throw new Error(await errorText(resp));
    const keys = await inboxKeys(base);
    const plain = WcpBox.open(new Uint8Array(await resp.arrayBuffer()),
      keys.publicKey, keys.secretKey);
    if (!plain) throw new Error("Your inbox key does not open this item.");
    return plain;
  }

  // inboxSeenKey stores the newest inbox item number this browser has
  // shown, so rows that arrived since are marked new once
  const inboxSeenKey = (user) => "wcp:inbox-seen:" + user;

  function fillInbox(rows) {
    const body = $("list-inbox");
    body.replaceChildren();
    const seen = Number(localStorage.getItem(inboxSeenKey(pageUser))) || 0;
    const newest = Math.max(0, ...rows.map((row) => Number(row.id) || 0));
    const fresh = rows.filter((row) => Number(row.id) > seen).length;
    $("inbox-new").textContent = fresh + " new";
    $("inbox-new").hidden = !fresh;
    if (newest > seen) localStorage.setItem(inboxSeenKey(pageUser), String(newest));
    if (!rows.length) {
      body.append(el("tr", {}, [el("td", { className: "empty", colSpan: 4,
        textContent: "Nothing here." })]));
      return;
    }
    rows.sort((a, b) => Date.parse(b.sent_at) - Date.parse(a.sent_at));
    const extra = [];
    for (const row of rows) {
      const open = el("button", { type: "button", className: "small",
        textContent: "Open" });
      open.onclick = () => open === openedButton ? closeViewer() :
        openEntry("inbox " + row.id, row.name, open, () => loadInboxItem(row.id));
      const keep = el("button", { type: "button", className: "small quiet",
        textContent: "Keep" });
      const remove = el("button", { type: "button", className: "small quiet danger",
        textContent: "Delete" });
      remove.onclick = () => removeInboxItem(row.id);
      const actions = el("td", { className: "actions" }, [open, keep, remove]);
      keep.onclick = () => offerChoices(actions, [
        ["Temp", () => keepInboxItem(row, "temp")],
        ["Perm", () => keepInboxItem(row, "permanent")],
      ]);
      const file = el("td", { className: "file" }, [row.name, el("span",
        { className: "from", textContent: " from " + row.from })]);
      if (Number(row.id) > seen) {
        file.prepend(el("span", { className: "new", textContent: "new " }));
      }
      file.title = row.name + " from " + row.from;
      const tr = el("tr", {}, [
        el("td", { className: "code", textContent: row.id }),
        file,
        el("td", { className: "when", textContent: shortDate(new Date(row.sent_at)) }),
        actions,
      ]);
      // Inbox items come from others, so they take Open or Keep, not a
      // double click
      if (body.children.length >= SHOWN_ROWS) extra.push(tr);
      body.append(tr);
    }
    if (extra.length) addShowAll(body, extra);
  }

  // keepInboxItem stores an inbox item as a temporary or permanent code,
  // then removes it from the inbox
  async function keepInboxItem(row, mode) {
    fail("list-error", "");
    try {
      const plain = await loadInboxItem(row.id);
      const newline = plain.indexOf(10);
      let label;
      if (newline > 0 && NAME_PREFIX.every((b, i) => plain[i] === b)) {
        const name = new TextDecoder().decode(plain.subarray(NAME_PREFIX.length,
          newline));
        label = sealLabel("name", plain.length - newline - 1, name);
      } else {
        let text = null;
        try {
          text = new TextDecoder("utf-8", { fatal: true }).decode(plain);
        } catch (err) {
          // Not text: listed as data
        }
        label = text === null ? sealLabel("data", plain.length, "") :
          sealLabel("text", plain.length, preview(text));
      }
      await saveUpload(plain, label, mode);
      const resp = await request("/" + encodeURIComponent(pageUser) + "/inbox/" +
        row.id, { method: "DELETE" });
      if (!resp.ok && resp.status !== 404) throw new Error(await errorText(resp));
    } catch (err) {
      fail("list-error", err.message);
      return;
    }
    refresh();
  }

  async function removeInboxItem(id) {
    if (!confirm("Delete inbox item " + id + "?")) return;
    fail("list-error", "");
    try {
      const resp = await request("/" + encodeURIComponent(pageUser) + "/inbox/" + id,
        { method: "DELETE" });
      if (!resp.ok && resp.status !== 404) throw new Error(await errorText(resp));
    } catch (err) {
      fail("list-error", err.message);
      return;
    }
    refresh();
  }

  // bufferRows asks what the buffer holds; a server too old to say
  // gets a plain row that can still be opened
  async function bufferRows(base) {
    const resp = await request(base + "/check?mode=all&kind=buffer");
    if (!resp.ok) {
      return [{ code: "buffer", filename: "your last push", uploaded_at: "" }];
    }
    return resp.json();
  }

  // fillBuffer lists the buffer, or an empty row with its buttons off
  function fillBuffer(rows) {
    const body = $("list-buffer");
    if (rows.length) {
      fill(body, rows);
      // fill adds its rows before its first wait; the heading already
      // says Buffer, so the newest row shows only its text
      for (const cell of body.querySelectorAll("td.code")) {
        if (cell.textContent === "buffer") cell.textContent = "";
      }
      return;
    }
    const buttons = ["Open", "Delete"].map((text, i) => el("button", {
      type: "button", disabled: true, textContent: text,
      className: i ? "small quiet danger" : "small",
    }));
    body.replaceChildren(el("tr", {}, [
      el("td", { className: "file empty", colSpan: 2, textContent: "Empty" }),
      el("td", { className: "when" }),
      el("td", { className: "actions" }, buttons),
    ]));
  }

  async function fill(body, rows) {
    body.replaceChildren();
    if (!rows.length) {
      const empty = el("td", { className: "empty", colSpan: 4,
        textContent: "Nothing here." });
      body.append(el("tr", {}, [empty]));
      return;
    }
    const time = (row) => Date.parse(row.uploaded_at) || 0;
    rows = rows.slice().sort((a, b) => time(b) - time(a));
    const sealed = [];
    const extra = [];
    for (const row of rows) {
      const when = row.uploaded_at ? shortDate(new Date(row.uploaded_at)) : "";
      const file = el("td", { className: "file", textContent: plainName(row) });
      file.title = file.textContent;
      const openButton = el("button", { type: "button", className: "small",
        textContent: "Open" });
      openButton.onclick = () => openButton === openedButton ? closeViewer() :
        openEntry(row.code, row.name || "", openButton);
      const deleteButton = el("button", { type: "button",
        className: "small quiet danger", textContent: "Delete" });
      deleteButton.onclick = () => removeEntry(row.code);
      const buttons = [openButton, deleteButton];
      const actions = el("td", { className: "actions" }, buttons);
      if (!/^(buffer|b\d)$/.test(row.code)) {
        const shareButton = el("button", { type: "button", className: "small quiet",
          textContent: "Share" });
        shareButton.onclick = () => offerChoices(actions, [
          ["24h", () => shareEntry(row.code, "web")],
          ["Once", () => shareEntry(row.code, "once")],
        ]);
        actions.append(shareButton);
      }
      const tr = el("tr", {}, [
        el("td", { className: "code", textContent: row.code }),
        file,
        el("td", { className: "when", textContent: when }),
        actions,
      ]);
      takeOnDoubleClick(tr, () => loadEntry(row.code, () => {}),
        () => (row.name || row.code).replace(/\.txt$/, ""));
      if (body.children.length >= SHOWN_ROWS) extra.push(tr);
      body.append(tr);
      if (row.label) sealed.push([row, file]);
    }
    if (extra.length) addShowAll(body, extra);

    // Each label takes a key derivation, so they open one at a time
    for (const [row, file] of sealed) {
      await pause();
      const label = openLabel(row.label);
      if (!label) {
        file.textContent = "(another key)";
        continue;
      }
      row.name = label.kind === "name" ? label.value : "";
      file.textContent = label.kind === "name" ? label.value :
        label.kind === "text" ? "\u201c" + label.value + "\u201d" : "data";
      file.title = file.textContent;
    }
  }

  // addShowAll hides the rows past SHOWN_ROWS behind a toggle that
  // stays as the user left it when the list refreshes
  function addShowAll(body, extra) {
    const toggle = el("button", { type: "button", className: "link" });
    const apply = () => {
      const open = expanded.has(body.id);
      for (const tr of extra) tr.hidden = !open;
      toggle.textContent = open ? "Show fewer" :
        "Show all (" + extra.length + " more)";
    };
    toggle.onclick = () => {
      if (expanded.has(body.id)) {
        expanded.delete(body.id);
        if (extra.some((tr) => tr.contains(openedButton))) closeViewer();
      } else {
        expanded.add(body.id);
      }
      apply();
    };
    const cell = el("td", { className: "more", colSpan: 4 }, [toggle]);
    body.append(el("tr", { className: "more-row" }, [cell]));
    apply();
  }

  // offerChoices swaps a row's buttons for one per [text, action] pair
  // and a Cancel; choosing one puts the row's buttons back first
  function offerChoices(actions, choices) {
    const normal = [...actions.children];
    const button = (text, action) => {
      const b = el("button", { type: "button", className: "small quiet",
        textContent: text });
      b.onclick = () => {
        actions.replaceChildren(...normal);
        if (action) action();
      };
      return b;
    };
    actions.replaceChildren(...choices.map(([text, action]) => button(text, action)),
      button("Cancel"));
  }

  // shareEntry uploads one of the user's entries again as a share under
  // a new one-time key and shows its link; mode "once" makes it work
  // for one download
  async function shareEntry(code, mode) {
    fail("list-error", "");
    const base = "/" + encodeURIComponent(pageUser);
    try {
      const resp = await request(base + "/" + code);
      if (!resp.ok) throw new Error(await errorText(resp));
      const plain = unseal(new Uint8Array(await resp.arrayBuffer()), login.key);

      const head = new TextDecoder().decode(plain.subarray(0, 300));
      const newline = head.indexOf("\n");
      let label;
      if (head.startsWith("wcp-name:") && newline > 0) {
        const nameBytes = encoder.encode(head.slice(0, newline + 1)).length;
        label = sealLabel("name", plain.length - nameBytes, head.slice(9, newline));
      } else {
        label = sealLabel("text", plain.length, preview(new TextDecoder().decode(plain)));
      }

      const key = randomKey(12);
      const form = new FormData();
      form.append("user", pageUser);
      form.append("mode", mode);
      form.append("filename", "");
      form.append("label", label);
      form.append("data", new Blob([WcpCrypto.encrypt(plain, key)]), "upload");
      const up = await request("/upload", { method: "POST", body: form });
      if (!up.ok) throw new Error(await errorText(up));
      const share = (await up.text()).trim();

      const link = location.origin + base + "/" + share + "#" + key;
      try { await navigator.clipboard.writeText(link); } catch (err) { /* shown below */ }
      const reach = mode === "once" ? "once, within 24h" : "for 24h";
      prompt("Share link for " + code + ", copied. Anyone can open it " +
        reach + ":", link);
    } catch (err) {
      fail("list-error", err.message);
    }
  }

  // randomKey returns n letters and digits from the browser's secure random source
  function randomKey(n) {
    const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
    const out = [];
    const byte = new Uint8Array(1);
    while (out.length < n) {
      crypto.getRandomValues(byte);
      if (byte[0] < 248) out.push(alphabet[byte[0] % 62]);
    }
    return out.join("");
  }

  // removeEntry deletes one of the user's entries after asking
  async function removeEntry(code) {
    const what = code === "buffer" ? "your buffer" : code;
    const warning = code.startsWith("p") ? " It is permanent: this is for good." : "";
    if (!confirm("Delete " + what + "?" + warning)) return;
    fail("list-error", "");
    try {
      const resp = await request("/" + encodeURIComponent(pageUser) + "/" + code,
        { method: "DELETE" });
      if (!resp.ok && resp.status !== 404) throw new Error(await errorText(resp));
    } catch (err) {
      fail("list-error", err.message);
      return;
    }
    refresh();
  }

  // shortDate formats a time as "20 Dec 22:29"
  function shortDate(d) {
    return d.toLocaleDateString(undefined, { day: "numeric", month: "short" }) + " " +
      d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  }

  // plainName is what a row shows before, or without, its label
  function plainName(row) {
    if (row.label) return "…";
    if (["", "paste.txt", "stdin.txt"].includes(row.filename)) return "text";
    if (row.code !== "buffer") row.name = row.filename;
    return row.filename;
  }

  // openLabel decrypts an upload's label into its kind, size and value
  function openLabel(sealed) {
    let plain;
    try {
      plain = new TextDecoder().decode(WcpCrypto.decrypt(sealed, login.key));
    } catch (err) {
      return null;
    }
    const first = plain.indexOf(":"), second = plain.indexOf(":", first + 1);
    if (first < 0 || second < 0) return null;
    return { kind: plain.slice(0, first), size: Number(plain.slice(first + 1, second)),
      value: plain.slice(second + 1) };
  }

  // sealLabel encrypts what a listing shows for an upload: a file's
  // name, or the start of a text on one line
  function sealLabel(kind, size, value) {
    return WcpCrypto.encrypt(encoder.encode(kind + ":" + size + ":" + value), login.key);
  }

  function preview(text) {
    const runes = Array.from(text.trim().split(/\s+/).join(" "));
    return runes.length <= PREVIEW_LEN ? runes.join("") :
      runes.slice(0, PREVIEW_LEN).join("") + "\u2026";
  }

  // closeViewer folds away an opened entry and puts the viewer back
  // outside the lists, which refresh rebuilds
  function closeViewer() {
    const viewer = $("viewer");
    viewer.hidden = true;
    $("viewer-home").append(viewer);
    for (const row of document.querySelectorAll("tr.viewer-row")) row.remove();
    if (openedButton) openedButton.textContent = "Open";
    openedButton = null;
  }

  // loadEntry fetches and decrypts one of the user's codes
  async function loadEntry(code, status = (text) => {
    $("viewer-status").textContent = text;
  }) {
    const resp = await request("/" + encodeURIComponent(pageUser) + "/" + code);
    if (resp.status === 404) {
      throw new Error(code === "buffer" ? "Your buffer is empty." :
        "This entry is gone. It may have expired.");
    }
    if (!resp.ok) throw new Error(await errorText(resp));
    const bytes = new Uint8Array(await resp.arrayBuffer());
    status("Decrypting…");
    await pause();
    try {
      return unseal(bytes, login.key);
    } catch (err) {
      throw new Error("Your key doesn't open this. It was likely uploaded with " +
        "another key.");
    }
  }

  // openEntry fetches, opens and shows an entry in a row under its own
  async function openEntry(code, filename, button, load = loadEntry) {
    closeViewer();
    const viewer = $("viewer");
    const cell = el("td", { colSpan: 4 }, [viewer]);
    button.closest("tr").after(el("tr", { className: "viewer-row" }, [cell]));
    button.textContent = "Close";
    openedButton = button;
    viewer.hidden = false;
    $("viewer-title").textContent = code + (filename ? " · " + filename : "");
    $("viewer-result").replaceChildren();
    fail("viewer-error", "");
    $("viewer-status").textContent = "Fetching…";
    viewer.scrollIntoView({ behavior: "smooth", block: "nearest" });
    try {
      const fallback = (filename || code).replace(/\.txt$/, "");
      const item = classify(await load(code), fallback);
      if (item.text === undefined) {
        $("viewer-title").textContent = code + " · " + item.name;
      }
      render($("viewer-result"), item, true);
    } catch (err) {
      fail("viewer-error", err.message);
    }
    $("viewer-status").textContent = "";
  }

  // saveUpload encrypts plain with the user's key and stores it as
  // mode (temp, permanent or buffer), returning its code
  async function saveUpload(plain, label, mode, sending) {
    const form = new FormData();
    form.append("user", pageUser);
    form.append("mode", mode);
    form.append("filename", "");
    form.append("label", label);
    form.append("data", new Blob([WcpCrypto.encrypt(plain, login.key)]), "upload");
    if (sending) sending();
    const resp = await request("/upload", { method: "POST", body: form });
    if (!resp.ok) throw new Error(await errorText(resp));
    return (await resp.text()).trim();
  }

  // pickedSize is what the picked files come to as one upload, or with
  // each set the largest of them
  function pickedSize(files, each) {
    const sizes = files.map((file) => file.size);
    return each ? Math.max(...sizes) : sizes.reduce((sum, size) => sum + size, 0);
  }

  // pickedFile reads the picked files as one: the file itself, or with
  // several, a zip of them named after how many there are
  async function pickedFile(files, status) {
    const entries = [];
    for (const file of files) {
      status.textContent = "Reading " + file.name + "…";
      entries.push({ name: file.name, bytes: new Uint8Array(await file.arrayBuffer()),
        date: new Date(file.lastModified) });
    }
    if (entries.length === 1) return entries[0];
    status.textContent = "Zipping " + entries.length + " files…";
    await pause();
    return { name: entries.length + "-files.zip", bytes: WcpZip.build(entries) };
  }

  // namedPlain puts the wcp-name header that tells wcp the file's name
  // in front of its bytes
  function namedPlain(name, bytes) {
    const head = encoder.encode("wcp-name:" + name + "\n");
    const plain = new Uint8Array(head.length + bytes.length);
    plain.set(head);
    plain.set(bytes, head.length);
    return plain;
  }

  // showPicked shows the picked files' names in full colour with an ×
  // to clear them, and offers a zip or a code each once more than one
  // file is picked
  function showPicked() {
    const count = $("upload-file").files.length;
    $("upload-file").classList.toggle("picked", count > 0);
    $("upload-clear").hidden = !count;
    $("upload-bundle").hidden = count < 2;
  }

  // fitUploadText sizes the upload box to its text: one line when empty
  function fitUploadText() {
    const box = $("upload-text");
    box.style.height = "auto";
    box.style.height = box.scrollHeight + 2 + "px";
  }

  // maskPinInput turns the PIN field into a text field drawn as dots
  // where the browser can, since browsers offer to save any password
  // field's contents as a password
  function maskPinInput() {
    if (!CSS.supports("-webkit-text-security", "disc")) return;
    const input = $("pin-input");
    input.type = "text";
    input.classList.add("masked");
  }

  async function upload(event) {
    event.preventDefault();
    fail("upload-error", "");
    const status = $("upload-status");
    const files = Array.from($("upload-file").files);
    const text = $("upload-text").value;
    const mode = $("upload-mode").value;
    const each = files.length > 1 && $("upload-bundle").value === "each";
    if (!files.length && !text) {
      fail("upload-error", "Type some text or pick a file first.");
      return;
    }
    if (each && mode === "buffer") {
      fail("upload-error", "The buffer holds one upload: pick Zip.");
      return;
    }
    if (files.length && pickedSize(files, each) > MAX_UPLOAD) {
      fail("upload-error", (files.length === 1 ? "That file is" : each ?
        "One of the files is" : "Together they come to") + " over " +
        humanSize(MAX_UPLOAD) + ", the most this page encrypts. " +
        (files.length > 1 && !each ? "Pick A code each, or use" : "Use") +
        " wcp itself for larger files.");
      return;
    }

    // Each job reads and labels one upload when its turn comes
    const jobs = [];
    if (!files.length) {
      const plain = encoder.encode(text);
      jobs.push(async () => ({ plain, label: sealLabel("text", plain.length,
        preview(text)) }));
    } else {
      for (const group of each ? files.map((file) => [file]) : [files]) {
        jobs.push(async () => {
          const file = await pickedFile(group, status);
          return { plain: namedPlain(file.name, file.bytes),
            label: sealLabel("name", file.bytes.length, file.name) };
        });
      }
    }

    const codes = [];
    try {
      for (const [i, job] of jobs.entries()) {
        const { plain, label } = await job();
        const of = jobs.length > 1 ? " " + (i + 1) + " of " + jobs.length : "";
        status.textContent = "Encrypting" + of + "…";
        await pause();
        codes.push(await saveUpload(plain, label, mode, () => {
          status.textContent = "Uploading" + of + "…";
        }));
      }
    } catch (err) {
      status.textContent = codes.length ? "Saved " + codes.length + " before it " +
        "stopped." : "";
      fail("upload-error", err.message);
      refresh();
      return;
    }
    status.textContent = codes[0] === "buffer" ? "Saved to your buffer." :
      "Saved as " + codes.map((code) => pageUser + "/" + code).join(", ") + ".";
    $("upload-form").reset();
    showPicked();
    refresh();
  }

  async function forget() {
    if (!confirm("Sign this browser out? You will need a new wcp invite --web " +
      "link to sign it in again.")) {
      return;
    }
    try {
      await postJSON("/" + encodeURIComponent(pageUser) + "/browser/forget",
        { browser: login.browser });
    } catch (err) {
      // Signing out locally still matters when the server is unreachable
    }
    signedOut("");
  }


  // Start

  function openUserPage(user) {
    pageUser = user;
    for (const who of document.querySelectorAll(".who")) who.textContent = user;
    document.title = user + " · wcp";

    $("signin-form").onsubmit = (event) => {
      event.preventDefault();
      const text = $("signin-input").value;
      const link = parseJoin(text);
      const share = link ? null : parseShare(text);
      // A share pasted here opens on its own page
      if (share && /^s[0-9a-z]{5,6}$/.test(share.code)) {
        location.href = "/" + share.user + "/" + share.code + "#" + share.key;
        return;
      }
      if (!link) {
        fail("signin-error", "That does not look like a sign-in link, join line " +
          "or share.");
        return;
      }
      if (link.user !== pageUser) {
        location.href = "/" + link.user + "#join=" + link.code + "-" + link.key;
        return;
      }
      fail("signin-error", "");
      join(link.code, link.key);
    };
    $("pin-other").onclick = () => {
      if (confirm("Sign this browser out?")) signedOut("");
    };
    $("upload-form").onsubmit = upload;
    $("upload-file").onchange = showPicked;
    $("upload-clear").onclick = () => {
      $("upload-file").value = "";
      showPicked();
    };
    $("ask-form").onsubmit = makeUploadLink;
    $("viewer-close").onclick = closeViewer;
    $("refresh").onclick = refreshClicked;
    $("lock").onclick = () => location.reload();
    $("upload-text").oninput = fitUploadText;
    $("upload-form").onreset = () => setTimeout(fitUploadText);
    maskPinInput();
    $("forget").onclick = forget;
    $("change-pin").onclick = changePin;

    const hash = decodeURIComponent(location.hash.slice(1));
    if (hash.startsWith("join=")) {
      // Drop the one-time code from the address bar and history
      history.replaceState(null, "", location.pathname);
      const link = parseJoin(user + "#" + hash);
      if (link) {
        join(link.code, link.key);
        return;
      }
    }
    let saved = null;
    try {
      saved = JSON.parse(localStorage.getItem(storageKey(user)));
    } catch (err) {
      // A damaged entry is treated as no sign-in
    }
    if (saved && saved.browser && saved.sealed) {
      unlock(saved);
      return;
    }
    showSignin();
  }

  // Upload links: someone without a login sends one file to a user's
  // inbox, sealed in this browser to the user's inbox key

  // openUploadLink shows the page a link's holder sends a file from
  async function openUploadLink(user, code) {
    show("request");
    for (const who of document.querySelectorAll(".who")) who.textContent = user;
    document.title = "Send to " + user + " · wcp";
    const path = "/" + encodeURIComponent(user) + "/requests/" + code;
    let info;
    try {
      const resp = await fetch(path, { headers: { Accept: "application/json" } });
      if (!resp.ok) throw new Error(await errorText(resp));
      info = await resp.json();
    } catch (err) {
      const message = err.message;
      fail("request-error", message.charAt(0).toUpperCase() + message.slice(1) + ".");
      return;
    }
    if (info.note) {
      $("request-note").textContent = info.note;
      $("request-note").hidden = false;
    }
    $("request-limits").textContent = "Up to " + humanSize(info.max_bytes) +
      ". This link works once.";
    $("request-form").hidden = false;
    $("request-form").onsubmit = (event) => sendToLink(event, path, info);
  }

  async function sendToLink(event, path, info) {
    event.preventDefault();
    fail("request-error", "");
    const status = $("request-status");
    const files = Array.from($("request-file").files);
    const text = $("request-text").value;
    if (!files.length && !text) {
      fail("request-error", "Pick a file or type some text first.");
      return;
    }
    const limit = Math.min(info.max_bytes, MAX_UPLOAD);
    if (files.length && pickedSize(files, false) > limit) {
      fail("request-error", (files.length > 1 ? "Together they come to" :
        "That file is") + " over " + humanSize(limit) + ".");
      return;
    }

    // The link works once, so several files go as one zip
    let plain, label;
    if (files.length) {
      const file = await pickedFile(files, status);
      plain = namedPlain(file.name, file.bytes);
      label = "name:" + file.bytes.length + ":" + file.name;
    } else {
      plain = encoder.encode(text);
      label = "text:" + plain.length + ":" + preview(text);
    }
    status.textContent = "Preparing…";
    await pause();
    const recipient = fromBase64(info.public);
    const form = new FormData();
    form.append("label", toBase64(WcpBox.seal(encoder.encode(label), recipient)));
    form.append("data", new Blob([WcpBox.seal(plain, recipient)]), "upload");

    status.textContent = "Sending…";
    $("request-form").querySelector("button").disabled = true;
    try {
      const resp = await fetch(path, { method: "POST", body: form });
      if (!resp.ok) throw new Error(await errorText(resp));
    } catch (err) {
      status.textContent = "";
      fail("request-error", err.message);
      return;
    }
    $("request-form").hidden = true;
    $("request-done").hidden = false;
  }

  // makeUploadLink makes a link on the signed-in user's page, setting
  // up their inbox keys first if no device has yet
  async function makeUploadLink(event) {
    event.preventDefault();
    fail("ask-error", "");
    const base = "/" + encodeURIComponent(pageUser);
    const settings = { note: $("ask-note").value.trim() };
    try {
      let resp = await postJSON(base + "/requests", settings);
      if (resp.status === 409) {
        await createInboxKeys(base);
        resp = await postJSON(base + "/requests", settings);
      }
      if (!resp.ok) throw new Error(await errorText(resp));
      const link = await resp.json();
      const url = location.origin + base + "/" + link.code;
      const shown = el("code", { textContent: url });
      const copy = offerCopy(url, "link");
      $("ask-status").replaceChildren("Works once, until " +
        shortDate(new Date(link.expires)) + ":",
        el("span", { className: "made-link" }, [shown, copy]));
      $("ask-form").querySelector("input").value = "";
    } catch (err) {
      fail("ask-error", err.message);
    }
  }

  // createInboxKeys makes the user's inbox key pair, its private half
  // sealed with their key, as wcp inbox does on its first run
  async function createInboxKeys(base) {
    const pair = nacl.box.keyPair();
    const sealed = WcpCrypto.encrypt(encoder.encode(toBase64(pair.secretKey)),
      login.key);
    const resp = await request(base + "/keys", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ public: toBase64(pair.publicKey), sealed_private: sealed }),
    });
    // 409: another device set them up first, which is just as good
    if (!resp.ok && resp.status !== 409) throw new Error(await errorText(resp));
  }

  function toBase64(bytes) {
    let text = "";
    for (let i = 0; i < bytes.length; i += 0x8000) {
      text += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    }
    return btoa(text);
  }

  function fromBase64(text) {
    return Uint8Array.from(atob(text), (c) => c.charCodeAt(0));
  }

  function init() {
    const parts = location.pathname.split("/").filter(Boolean);
    if (parts.length === 2 && /^r[0-9a-z]{6}$/.test(parts[1])) {
      openUploadLink(decodeURIComponent(parts[0]), parts[1]);
      return;
    }
    if (parts.length === 2) {
      openShare(decodeURIComponent(parts[0]), parts[1].toLowerCase(),
        decodeURIComponent(location.hash.slice(1)));
      return;
    }
    // "share" is no user: /share is where people look to open one
    if (parts.length === 1 && parts[0] !== "share") {
      openUserPage(decodeURIComponent(parts[0]));
      return;
    }
    show("landing");
    $("open-form").addEventListener("submit", (event) => {
      event.preventDefault();
      const share = parseShare($("share-input").value);
      if (!share) {
        fail("open-error", "That does not look like a share code or link.");
        return;
      }
      location.href = "/" + share.user + "/" + share.code + "#" + share.key;
    });
  }

  init();
})();
