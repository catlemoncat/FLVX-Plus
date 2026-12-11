from pathlib import Path
import re, sqlite3
src=(Path(__file__).resolve().parents[1]/'go-backend/internal/store/repo/plus_sessions.go').read_text()
where=re.search(r'const plusRevokeSessionWhere = `([^`]+)`',src).group(1)
c=sqlite3.connect(':memory:')
c.executescript('''CREATE TABLE "user"(id INTEGER PRIMARY KEY,created_time INTEGER,status INTEGER,role_id INTEGER,pwd TEXT,password_changed_at INTEGER,flow INTEGER); INSERT INTO "user" VALUES(1,100,1,0,'hash',1000,99),(2,100,1,0,'other',1000,88);''')
q='UPDATE "user" SET password_changed_at=? WHERE '+where
assert c.execute(q,(2000,1,100,0,'hash',1000,1500)).rowcount==1
assert c.execute(q,(3000,1,100,0,'hash',1000,1500)).rowcount==0
assert c.execute(q,(3000,1,100,0,'wrong',2000,2500)).rowcount==0
assert c.execute(q,(3000,1,101,0,'hash',2000,2500)).rowcount==0
assert c.execute(q,(3000,1,100,1,'hash',2000,2500)).rowcount==0
assert c.execute(q,(3000,1,100,0,'hash',2000,2000)).rowcount==0
assert c.execute('SELECT pwd,password_changed_at,flow FROM "user" ORDER BY id').fetchall()==[('hash',2000,99),('other',1000,88)]
print('SQLite revocation predicate: stale token, identity, password, role, isolation and quota preservation PASS')
