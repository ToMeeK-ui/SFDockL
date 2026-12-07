#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Records all screenshots for the docs in a demo environment (English only).

    python3 tools/demo/record.py                 # writes docs/bilder/en/
    python3 tools/demo/record.py --out /tmp/x    # somewhere else, e.g. to check the interface

Needs Go, Google Chrome or Chromium and `pip install websocket-client`.
Builds SFDockL and the demo FTP server (backend/cmd/demo), uploads demo SFDL
files with funny home video titles and writes the images. The German docs use
the English images too. Everything runs on 127.0.0.1 in tools/demo/.work/
(ignored by git).
"""
import base64, http.cookiejar, json, os, shutil, sqlite3, subprocess, sys, tempfile, time, urllib.error, urllib.request, uuid

import websocket  # pip install websocket-client

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
WORK = os.path.join(ROOT, "tools", "demo", ".work")
BIN = os.path.join(tempfile.gettempdir(), "sfdockl-demo")  # local disk: network shares may lock fresh .exe files
EXE = ".exe" if os.name == "nt" else ""
APP, FTP, CDP = 3091, 2121, 9333
BASE = f"http://127.0.0.1:{APP}"
PASSWORD = "demo-passwort"  # see backend/cmd/demo

LANG = "en"
# Settings pages that get their own image (settings-<page>.png)
SECTIONS = ["paths", "downloads", "connection", "files", "sort", "watchlist", "security", "speedreport", "notify", "log"]

# Texts that end up in the screenshots
TEXT = {"line": "1 Gbit/50 fiber", "by": "Family archive", "keys": [("Phone shortcut", "upload"), ("Home Assistant", "control")],
        "conn": "Home server"}
# The finished jobs are moved back in time so the history looks lived in (days ago, in upload order).
DAYS_AGO = [150, 63, 34, 13, 1, 95]
# Local paths are replaced by the container paths before the screenshots.
# Same layout as deploy/docker-compose.yml: one mount for everything.
CONTAINER = {"sfdl": "/sfdl", "work": "/media/Download/.sfdockl", "target": "/media/Download", "media": "/media"}
# Watchlist: made-up series (title, episodes per season, episodes already downloaded per season).
# They go straight into the database, so xREL is never asked.
SHOWS = [("Backyard Builders", [8, 4], [5, 0]), ("Garden Gnome Mysteries", [6], [6]), ("The Neighborhood Watch", [10, 6], [10, 3])]


def log(*a):
    print(*a, flush=True)


def chrome_path():
    for p in [os.environ.get("CHROME", ""), r"C:\Program Files\Google\Chrome\Application\chrome.exe",
              r"C:\Program Files (x86)\Google\Chrome\Application\chrome.exe",
              "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"]:
        if p and os.path.exists(p):
            return p
    for n in ["google-chrome", "google-chrome-stable", "chromium", "chromium-browser"]:
        if shutil.which(n):
            return shutil.which(n)
    sys.exit("Chrome not found, set CHROME=/path/to/chrome")


class Api:
    def __init__(self):
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        self.csrf = ""

    def call(self, method, path, body=None, raw=None, ctype=None):
        data, h = None, {}
        if raw is not None:
            data, h["Content-Type"] = raw, ctype
        elif body is not None:
            data, h["Content-Type"] = json.dumps(body).encode(), "application/json"
        if self.csrf:
            h["X-CSRF-Token"] = self.csrf
        req = urllib.request.Request(BASE + "/api/v1" + path, data=data, headers=h, method=method)
        try:
            with self.op.open(req) as r:
                return json.loads(r.read() or b"null")
        except urllib.error.HTTPError as e:
            raise SystemExit(f"{method} {path}: {e.code} {e.read()[:300]}")

    def session(self):
        return next(c.value for c in self.jar if c.name == "sfdockl_session")

    def upload(self, path):
        bnd = uuid.uuid4().hex
        name = os.path.basename(path).split("-", 1)[1]  # "1-Name.sfdl" -> "Name.sfdl"
        body = (f'--{bnd}\r\nContent-Disposition: form-data; name="file"; filename="{name}"\r\n'
                "Content-Type: application/xml\r\n\r\n").encode() + open(path, "rb").read() + f"\r\n--{bnd}--\r\n".encode()
        return self.call("POST", "/jobs", raw=body, ctype="multipart/form-data; boundary=" + bnd)


class Browser:
    def __init__(self):
        self.prof = tempfile.mkdtemp(prefix="sfdockl-cdp")
        self.proc = subprocess.Popen([chrome_path(), "--headless=new", f"--remote-debugging-port={CDP}", f"--user-data-dir={self.prof}",
                                      "--hide-scrollbars", "--no-first-run",
                                      # without this every reload keeps the old /events stream open (6 per host)
                                      "--disable-features=BackForwardCache", "about:blank"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        for _ in range(100):
            try:
                tabs = json.load(urllib.request.urlopen(f"http://127.0.0.1:{CDP}/json"))
                page = next(t for t in tabs if t["type"] == "page")
                break
            except Exception:
                time.sleep(0.2)
        self.ws = websocket.create_connection(page["webSocketDebuggerUrl"], timeout=30)
        self.n = 0
        self.errors = []
        self.cdp("Runtime.enable")
        self.cdp("Emulation.setEmulatedMedia", features=[{"name": "prefers-color-scheme", "value": "dark"}])
        self.desktop()

    def cdp(self, method, **params):
        self.n += 1
        self.ws.send(json.dumps({"id": self.n, "method": method, "params": params}))
        while True:
            m = json.loads(self.ws.recv())
            if m.get("method") == "Runtime.exceptionThrown":
                self.errors.append(m["params"]["exceptionDetails"].get("exception", {}).get("description", "?"))
            if m.get("method") == "Runtime.consoleAPICalled" and m["params"]["type"] == "error":
                self.errors.append(" ".join(str(a.get("value", a.get("description"))) for a in m["params"]["args"]))
            if m.get("id") == self.n:
                if "error" in m:
                    raise RuntimeError(f"{method}: {m['error']}")
                return m.get("result", {})

    def desktop(self):
        self.cdp("Emulation.setDeviceMetricsOverride", width=1280, height=800, deviceScaleFactor=1, mobile=False)

    def phone(self):
        self.cdp("Emulation.setDeviceMetricsOverride", width=390, height=844, deviceScaleFactor=2, mobile=True)

    def js(self, expr):
        r = self.cdp("Runtime.evaluate", expression=expr, awaitPromise=True, returnByValue=True)
        if "exceptionDetails" in r:
            raise RuntimeError(f"JS: {r['exceptionDetails'].get('exception', {}).get('description', r['exceptionDetails'])}")
        return r.get("result", {}).get("value")

    def open(self, hash_="", lang=""):
        """Loads the page fresh (closes sheets) and shows a view."""
        if lang:
            self.cdp("Page.addScriptToEvaluateOnNewDocument", source=f"try{{localStorage.setItem('sfdockl-lang','{lang}')}}catch(e){{}}")
        self.cdp("Page.navigate", url=f"{BASE}/?t={time.time()}")
        time.sleep(1.5)
        if hash_:
            self.js(f"location.hash = '{hash_}'")
            time.sleep(1.5)

    def wait(self, sel, then=""):
        """Waits for an element and runs JS on it (variable e)."""
        return self.js(f"""(async () => {{
            for (let i = 0; i < 100; i++) {{ const e = document.querySelector({json.dumps(sel)}); if (e) {{ {then}; return true; }}
              await new Promise(r => setTimeout(r, 100)); }}
            throw new Error("missing " + {json.dumps(sel)}); }})()""")

    def shot(self, path):
        time.sleep(1.2)
        data = self.cdp("Page.captureScreenshot", format="png")["data"]
        with open(path, "wb") as f:
            f.write(base64.b64decode(data))
        try:
            log("  ", os.path.relpath(path, ROOT))
        except ValueError:  # --out on another drive (Windows)
            log("  ", path)
        if self.errors:
            log("   browser errors:", self.errors)
            self.errors.clear()

    def close(self):
        self.proc.kill()
        self.proc.wait()
        shutil.rmtree(self.prof, ignore_errors=True)


def start(cmd, env=None, logname=""):
    out = open(os.path.join(WORK, logname), "w") if logname else subprocess.DEVNULL
    return subprocess.Popen(cmd, env={**os.environ, **(env or {})}, stdout=out, stderr=subprocess.STDOUT)


def wait_http(url):
    for _ in range(100):
        try:
            urllib.request.urlopen(url)
            return
        except Exception:
            time.sleep(0.2)
    raise SystemExit("not reachable: " + url)


def record(browser, out):
    lang = LANG
    d = os.path.join(WORK, lang)
    shutil.rmtree(d, ignore_errors=True)
    os.makedirs(d)
    subprocess.run([os.path.join(BIN, "demo" + EXE), "gen", d, lang], check=True)
    ftp = start([os.path.join(BIN, "demo" + EXE), "serve", d], logname=f"ftp-{lang}.log")
    cfg = os.path.join(d, "config")
    app_env = {"SFDOCKL_LISTEN": f"127.0.0.1:{APP}", "SFDOCKL_CONFIG": cfg}
    app = start([os.path.join(BIN, "sfdockl" + EXE)], app_env, f"app-{lang}.log")
    os.makedirs(out, exist_ok=True)
    os.makedirs(os.path.join(d, "media"), exist_ok=True)
    img = lambda name: os.path.join(out, name + ".png")
    try:
        wait_http(BASE + "/api/v1/health")
        # Setup page before the first account exists
        browser.open(lang=lang)
        browser.wait("input[type=password]")
        browser.shot(img("setup"))

        api = Api()
        api.csrf = api.call("POST", "/auth/setup", {"user": "demo", "password": "demo-demo-1", "sfdl_passwords": PASSWORD, "lang": lang})["csrf"]
        s = api.call("GET", "/settings")
        s["general"]["language"] = lang
        s["paths"].update(watch=os.path.join(d, "sfdl-in"), work=os.path.join(d, "work"), target=os.path.join(d, "target"))
        s["speed"]["limit_kbs"] = 30000
        s["speedreport"].update(connection=TEXT["line"], user=TEXT["by"])
        # Sort into the demo media folder, without asking xREL on the internet; "To review" comes later
        s["sort"].update(media_dir=os.path.join(d, "media"), xrel=False, review="never")
        s["verify"]["srrdb"] = False  # the demo releases are not on srrDB
        api.call("PUT", "/settings", s)
        for name, scope in TEXT["keys"]:
            api.call("POST", "/apikeys", {"name": name, "scope": scope})
        browser.cdp("Network.enable")
        browser.cdp("Network.setCookie", name="sfdockl_session", value=api.session(), url=BASE + "/", httpOnly=True)

        sfdl = sorted(os.path.join(d, "sfdl", f) for f in os.listdir(os.path.join(d, "sfdl")))
        for f in sfdl[:3]:
            api.upload(f)
        # Running downloads: wait until the first job is about half done
        for _ in range(300):
            jobs = api.call("GET", "/jobs")
            first = next((j for j in jobs if j["id"] == 1), None)
            if first and first.get("bytes_total") and first["bytes_done"] > first["bytes_total"] * 0.5:
                break
            time.sleep(0.5)
        browser.open("#/queue")
        browser.wait(".job[data-id='3']")
        browser.shot(img("queue"))
        browser.wait(".job[data-id='1'] .job-name", "e.click()")
        browser.wait(".sheet h4")
        browser.shot(img("details-running"))
        browser.wait(".sheet #log", "e.closest('.sheet').scrollTop = 1e6")
        browser.shot(img("details-log"))
        browser.phone()
        browser.open("#/queue")
        browser.wait(".job[data-id='3']")
        browser.shot(img("phone-queue"))
        browser.desktop()

        for f in sfdl[3:]:
            api.upload(f)
        for _ in range(900):
            if not api.call("GET", "/jobs"):
                break
            time.sleep(1)
        # One more download that waits under "To review" (the first SFDL again)
        s = api.call("GET", "/settings")
        dl = dict(s["downloads"])
        s["sort"]["review"] = "always"
        s["downloads"].update(duplicate_sfdl="allow", already_loaded="allow")
        api.call("PUT", "/settings", s)
        review_id = api.upload(sfdl[0])["results"][0]["job"]["id"]
        for _ in range(300):
            if any(j["id"] == review_id and j["status"] == "review" for j in api.call("GET", "/jobs")):
                break
            time.sleep(1)
        else:
            raise SystemExit('download did not reach "To review"')
        s["sort"].update(review="unsure", xrel=True)  # back to the defaults for the settings images
        s["verify"]["srrdb"] = True
        s["downloads"] = dl
        api.call("PUT", "/settings", s)
        app.terminate()
        app.wait()
        tidy(d, os.path.join(cfg, "sfdockl.db"))
        app = start([os.path.join(BIN, "sfdockl" + EXE)], app_env, f"app2-{lang}.log")
        wait_http(BASE + "/api/v1/health")

        browser.open("#/history")
        browser.wait(".row[data-id='6']")
        browser.shot(img("history"))
        browser.wait(".row[data-id='6']", "e.click()")
        browser.wait(".sheet h4")
        browser.shot(img("failed"))
        browser.open("#/history")
        browser.wait(".row[data-id='2']", "e.click()")
        browser.wait(".sheet #sr", "e.closest('.sheet').scrollTop = 1e6")
        browser.shot(img("speedreport"))
        browser.phone()
        browser.open("#/history")
        browser.wait(".row[data-id='6']")
        browser.shot(img("phone-history"))
        browser.desktop()
        browser.open("#/queue")
        browser.wait(f".job[data-id='{review_id}'] .job-name", "e.click()")
        browser.wait(".sheet [data-act='sort']")
        browser.shot(img("review"))

        # "Fetch the file list first": a download stops with its file list, one file gets unticked
        s = api.call("GET", "/settings")
        dl = dict(s["downloads"])
        s["downloads"].update(pick_files=True, duplicate_sfdl="allow", already_loaded="allow")
        api.call("PUT", "/settings", s)
        pick_id = api.upload(sfdl[1])["results"][0]["job"]["id"]
        for _ in range(300):
            if any(j["id"] == pick_id and j["status"] == "paused" for j in api.call("GET", "/jobs")):
                break
            time.sleep(0.5)
        else:
            raise SystemExit("download did not stop with its file list")
        s["downloads"] = dl
        api.call("PUT", "/settings", s)
        browser.open("#/queue")
        browser.wait(f".job[data-id='{pick_id}'] .job-sort [data-act='open']")
        browser.shot(img("queue-pick"))
        browser.wait(f".job[data-id='{pick_id}'] .job-sort [data-act='open']", "e.click()")
        browser.wait(".sheet [data-act='start']")
        browser.wait(".sheet .files .file:first-child input[data-f]", "e.click()")
        browser.wait(".sheet .files", "e.scrollIntoView({block: 'center'})")
        browser.shot(img("pick-files"))
        api.call("DELETE", f"/jobs/{pick_id}?files=1")

        bad_id = checksum_failed(os.path.join(cfg, "sfdockl.db"))
        browser.open("#/history")
        browser.wait(f".row[data-id='{bad_id}']", "e.click()")
        browser.wait(".sheet [data-act='accept']")
        browser.shot(img("failed-checksum"))

        watchlist(os.path.join(cfg, "sfdockl.db"))
        browser.open("#/watchlist")
        browser.wait(".wl-card .wl-title", "e.click()")
        browser.wait(".wl-body")
        browser.shot(img("watchlist"))

        browser.open("#/settings/passwords")
        browser.wait(".row[data-id]")
        browser.shot(img("passwords"))
        browser.open("#/settings/keys")
        browser.wait(".row[data-id]")
        browser.shot(img("api-keys"))
        for sec in SECTIONS:
            browser.open("#/settings/" + sec)
            browser.wait("#panel h3, #panel h2, #panel input, #panel select")
            browser.shot(img("settings-" + sec))

        # Create: saved connection to the demo FTP, one folder picked as a package
        api.call("POST", "/connections", {"name": TEXT["conn"], "host": "127.0.0.1", "port": FTP, "user": "family-ftp", "pass": "popcorn-2121"})
        browser.open("#/create")
        browser.wait("#cr-pick option:not([value='0'])", "const p = e.closest('select'); p.value = e.value; p.dispatchEvent(new Event('change'))")
        browser.wait("#cr-form", "e.requestSubmit()")
        browser.wait("#cr-browse .cr-item input[data-p]", "e.click()")
        browser.wait("#cr-browse [data-add='bulk']:not([disabled])", "e.click()")
        browser.wait("#cr-pkgs .cr-pkg")
        browser.shot(img("create"))
    finally:
        app.terminate()
        ftp.terminate()
        app.wait()
        ftp.wait()


def checksum_failed(db):
    """A download whose checksum still did not match after all retries (for "Sort in anyway")."""
    con = sqlite3.connect(db)
    now = int(time.time()) - 2 * 3600
    ref = lambda key, **args: json.dumps({"key": key, "args": args} if args else {"key": key})
    err = {"key": "jerr.detail", "args": {"kind": {"key": "kind.verify"}, "detail": {"key": "jerr.bad_files", "args": {"count": 2}}}}
    size = 1_734_000_000
    cur = con.execute("""INSERT INTO job (name,status,step,category,source,sfdl_name,uploader,description,host,bytes_total,bytes_done,files_total,files_done,
        created,started,finished,error,error_kind,error_ref,attempts) VALUES (?,'failed','verify','Movies','upload',?,'Grandpa',?,'#12ca17',?,?,6,6,?,?,?,?,'verify',?,1)""",
                      ("Grandpa.Flies.The.New.Drone.2025.1080p.HomeVideo", "Grandpa.Flies.The.New.Drone.2025.1080p.HomeVideo.sfdl",
                       "Grandpa.Flies.The.New.Drone.2025.1080p.HomeVideo", size, size, now - 600, now - 600, now,
                       "Checksum mismatch: Bad files: 2", json.dumps(err)))
    job = cur.lastrowid
    for i, (level, msg, r) in enumerate([
            ("info", "SFDL accepted (Uploaded)", ref("jl.accepted", source={"key": "source.upload"})),
            ("info", "Category: Movies", ref("jl.category", category="Movies")),
            ("info", "Files: 6", ref("jl.files", count=6, size=size, todo=6)),
            ("info", "Verified", ref("jl.verified", ok=4, bad=2, none=0)),
            ("warn", "Downloading again", ref("jl.reload_bad", count=2, round=1, rounds=2)),
            ("info", "Verified", ref("jl.verified", ok=4, bad=2, none=0)),
            ("warn", "Downloading again", ref("jl.reload_bad", count=2, round=2, rounds=2)),
            ("info", "Verified", ref("jl.verified", ok=4, bad=2, none=0)),
            ("error", "Checksum mismatch", json.dumps(err))]):
        con.execute("INSERT INTO job_log (job_id,ts,level,msg,ref) VALUES (?,?,?,?,?)", (job, now - 600 + i * 70, level, msg, r))
    con.commit()
    con.close()
    log("   checksum failure added")
    return job


def watchlist(db):
    """Puts the made-up SHOWS on the watchlist: releases as if from xREL, some episodes as finished downloads."""
    con = sqlite3.connect(db)
    now = int(time.time())
    for n, (title, seasons, have) in enumerate(SHOWS, 1):
        dot = title.replace(" ", ".")
        cur = con.execute("INSERT INTO watch_show (ext_id,title,res,lang,created,checked,synced) VALUES (?,?,1080,'english',?,?,1)",
                          (f"demo{n}", title, now - 40 * 86400, now))
        show = cur.lastrowid
        age = 0
        for season, (eps, got) in enumerate(zip(seasons, have), 1):
            for ep in range(1, eps + 1):
                name = f"{dot}.S{season:02d}E{ep:02d}.1080p.WEB.h264-DEMO"
                age += 1
                t = now - (len(seasons) * 12 - age) * 3 * 86400
                con.execute("INSERT INTO watch_release (show_id,xrel_id,dirname,season,episode,res,lang,size_mb,time) VALUES (?,?,?,?,?,1080,'english',?,?)",
                            (show, f"d{n}-{season}-{ep}", name, season, ep, 1400 + ep * 37, t))
                if ep <= got:
                    con.execute("INSERT INTO job (name,status,created,finished) VALUES (?,'done',?,?)", (name, t + 3600, t + 7200))
    con.commit()
    con.close()
    log("   watchlist filled")


def tidy(d, db):
    """Moves finished jobs back in time and shows container paths instead of local ones."""
    con = sqlite3.connect(db)
    ms = (con.execute("SELECT max(ts) FROM job_log").fetchone()[0] or 0) > 10**11
    for i, days in enumerate(DAYS_AGO):
        delta = days * 86400 + i * 4111
        con.execute("UPDATE job SET created=created-?, started=CASE WHEN started>0 THEN started-? ELSE 0 END, finished=finished-? WHERE id=?",
                    (delta, delta, delta, i + 1))
        con.execute("UPDATE job_log SET ts=ts-? WHERE job_id=?", (delta * (1000 if ms else 1), i + 1))
    local = {"sfdl": os.path.join(d, "sfdl-in"), "work": os.path.join(d, "work"), "target": os.path.join(d, "target"),
             "media": os.path.join(d, "media")}
    bs = "\\"  # Windows: the rest of a replaced path gets forward slashes
    for k in ["work", "target", "media", "sfdl"]:
        plain, escaped = local[k], json.dumps(local[k])[1:-1]  # job_log.ref and job.error_ref are JSON
        for table, col, old, sep in [("job", "work_dir", plain, bs), ("job", "target", plain, bs), ("job_log", "msg", plain, bs),
                                     ("job_log", "ref", escaped, bs * 2), ("job", "error_ref", escaped, bs * 2)]:
            con.execute(f"UPDATE {table} SET {col}=replace(replace({col}, ?, ?), ?, '/') WHERE instr({col}, ?) > 0",
                        (old, CONTAINER[k], sep, old))
    s = json.loads(con.execute("SELECT value FROM setting WHERE key='settings'").fetchone()[0])
    s["paths"].update(watch=CONTAINER["sfdl"], work=CONTAINER["work"], target=CONTAINER["target"])
    s["sort"]["media_dir"] = CONTAINER["media"]
    con.execute("UPDATE setting SET value=? WHERE key='settings'", (json.dumps(s),))
    con.commit()
    con.close()
    log("   history moved back, container paths set")


def main():
    args = sys.argv[1:]
    out = os.path.abspath(args[args.index("--out") + 1]) if "--out" in args else os.path.join(ROOT, "docs", "bilder", LANG)
    os.makedirs(WORK, exist_ok=True)
    os.makedirs(BIN, exist_ok=True)
    backend = os.path.join(ROOT, "backend")
    for name, pkg in [("sfdockl", "./cmd/sfdockl"), ("demo", "./cmd/demo")]:
        subprocess.run(["go", "build", "-o", os.path.join(BIN, name + EXE), pkg], cwd=backend, check=True)
    browser = Browser()
    try:
        record(browser, out)
    finally:
        browser.close()
    log("done")


if __name__ == "__main__":
    main()
