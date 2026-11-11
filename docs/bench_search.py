# Same job as cmd/engram/main.go (walk + parse sections + FTS5 index + one BM25 query), in Python, to compare.
import os, re, sqlite3, sys, time

t0 = time.perf_counter()
root, query = sys.argv[1], " ".join(sys.argv[2:])
word = re.compile(r"[\w]+", re.U)
norm = lambda s: " ".join(word.findall(s.lower()))
units = []
for dp, _, fs in os.walk(root):
    for f in fs:
        if not f.endswith(".md"):
            continue
        p = os.path.join(dp, f)
        rel = os.path.relpath(p, root).replace("\\", "/")
        title, heading, buf, front = f[:-3], "", [], False
        for n, line in enumerate(open(p, encoding="utf-8", errors="ignore").read().splitlines()):
            if n == 0 and line == "---":
                front = True
                continue
            if front:
                if line == "---":
                    front = False
                elif line.startswith("title:"):
                    title = line[6:].strip().strip("\"'")
                continue
            if line.startswith("#"):
                if buf or heading:
                    units.append((rel, title, heading, "\n".join(buf)))
                buf, heading = [], line.lstrip("#").strip()
            else:
                buf.append(line)
        if buf or heading:
            units.append((rel, title, heading, "\n".join(buf)))
t1 = time.perf_counter()
db = sqlite3.connect(":memory:")
db.execute("create virtual table u using fts5(title, heading, prose, ident, tokenize='porter unicode61')")
db.executemany("insert into u(rowid,title,heading,prose,ident) values (?,?,?,?,?)",
               [(i + 1, norm(t), norm(h), norm(p), norm(r)) for i, (r, t, h, p) in enumerate(units)])
t2 = time.perf_counter()
match = " OR ".join(f'"{w}"' for w in word.findall(query.lower()))
rows = db.execute("select rowid, bm25(u, 8, 6, 1, 3) s from u where u match ? order by s limit 5", (match,)).fetchall()
t3 = time.perf_counter()
print(f"{len(units)} sections | walk+parse {1000*(t1-t0):.0f}ms | index {1000*(t2-t1):.0f}ms | query {1000*(t3-t2):.0f}ms | in-script total {1000*(t3-t0):.0f}ms", file=sys.stderr)
