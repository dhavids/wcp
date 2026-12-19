// The wcp web page: open a share code or link, decrypt it here and offer
// it as a download (or show it, for text).
"use strict";

(() => {
  const $ = (id) => document.getElementById(id);

  function show(view) {
    for (const el of document.querySelectorAll("[data-view]")) el.hidden = el.id !== view;
  }

  function fail(id, message) {
    $(id).textContent = message;
    $(id).hidden = false;
  }

  function humanSize(n) {
    const units = ["bytes", "KB", "MB", "GB"];
    let i = 0;
    for (; n >= 1024 && i < units.length - 1; i++) n /= 1024;
    return (i ? n.toFixed(1) : n) + " " + units[i];
  }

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

  function offerDownload(button, bytes, name) {
    button.onclick = () => {
      const url = URL.createObjectURL(new Blob([bytes]));
      const a = document.createElement("a");
      a.href = url;
      a.download = name;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    };
  }

  async function openShare(user, code, key) {
    show("share");
    const status = $("share-status");
    if (!/^s[0-9a-z]{5}$/.test(code)) {
      fail("share-error", "Only share codes (starting with s) open in the browser. " +
        "Codes starting with t or p open with wcp itself.");
      return;
    }
    if (!key) {
      fail("share-error", "This link is missing its key: the part after # in a link, " +
        "or after - in a code.");
      return;
    }

    status.textContent = "Fetching " + user + "/" + code + "…";
    let text;
    try {
      const resp = await fetch("/" + encodeURIComponent(user) + "/" + code, {
        headers: { Accept: "text/plain" },
      });
      if (resp.status === 404) {
        status.textContent = "";
        fail("share-error", "No such share. It may have expired.");
        return;
      }
      if (!resp.ok) throw new Error(await resp.text());
      text = await resp.text();
    } catch (err) {
      status.textContent = "";
      fail("share-error", "Could not reach the server: " + err.message);
      return;
    }

    status.textContent = "Decrypting…";
    await new Promise((resolve) => setTimeout(resolve, 20));
    let plain;
    try {
      plain = WcpCrypto.decrypt(text, key);
    } catch (err) {
      status.textContent = "";
      fail("share-error",
        "This key does not open the share. Check you copied all of it.");
      return;
    }
    status.textContent = "";

    // Files carry their name on a first "wcp-name:" line
    const prefix = new TextEncoder().encode("wcp-name:");
    const newline = plain.indexOf(10);
    if (newline > 0 && prefix.every((b, i) => plain[i] === b)) {
      const name = new TextDecoder().decode(plain.subarray(prefix.length, newline));
      const body = plain.subarray(newline + 1);
      $("file-name").textContent = name;
      $("file-size").textContent = humanSize(body.length);
      offerDownload($("file-download"), body, name);
      $("share-file").hidden = false;
      return;
    }
    try {
      const strict = new TextDecoder("utf-8", { fatal: true });
      $("text-body").textContent = strict.decode(plain);
      offerDownload($("text-download"), plain, code + ".txt");
      $("share-text").hidden = false;
    } catch (err) {
      $("file-name").textContent = code;
      $("file-size").textContent = humanSize(plain.length);
      offerDownload($("file-download"), plain, code);
      $("share-file").hidden = false;
    }
  }

  function init() {
    const parts = location.pathname.split("/").filter(Boolean);
    if (parts.length === 2) {
      openShare(decodeURIComponent(parts[0]), parts[1].toLowerCase(),
        decodeURIComponent(location.hash.slice(1)));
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
