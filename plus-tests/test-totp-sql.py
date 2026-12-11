"""Exercise the exact repository CAS predicate on SQLite, not GORM."""
import re, sqlite3, pathlib, tempfile, concurrent.futures
root=pathlib.Path(__file__).resolve().parents[1]
s=(root/'go-backend/internal/store/repo/plus_totp.go').read_text()
where=re.search(r'const plusTOTPWhere = `([^`]+)`',s)[1]
with tempfile.TemporaryDirectory() as tmp:
 path=tmp+'/test.db'
 with sqlite3.connect(path) as db:
  db.execute('create table "user" (id integer primary key, created_time integer, status integer, role_id integer, pwd text, password_changed_at integer, plus_totp_secret text, plus_totp_step integer, flow integer)')
  db.execute('insert into "user" values(1,100,1,0,\'hash\',200,\'\',0,12345)')
  db.execute("alter table \"user\" add column plus_recovery_codes text not null default ''")
  assert db.execute('select plus_recovery_codes from "user"').fetchone()==('',)
 def update(values,snapshot):
  with sqlite3.connect(path,timeout=10) as db:
   return db.execute('update "user" set '+', '.join(k+'=?' for k in values)+' where '+where,tuple(values.values())+snapshot).rowcount
 def snapshot():
  with sqlite3.connect(path) as db:
   return db.execute('select id,created_time,role_id,pwd,password_changed_at,plus_totp_secret,plus_totp_step,plus_recovery_codes from "user"').fetchone()
 def race(values, snap):
  with concurrent.futures.ThreadPoolExecutor(max_workers=10) as pool:
   return sum(pool.map(lambda _:update(values,snap),range(20)))
 old=snapshot()
 assert update({'plus_totp_secret':'cipher','plus_totp_step':100,'password_changed_at':300,'plus_recovery_codes':'["a","b"]'},old)==1
 assert update({'pwd':'stale','password_changed_at':301},old)==0
 current=snapshot()
 assert race({'plus_totp_step':101},current)==1
 assert update({'plus_totp_secret':'','plus_totp_step':0,'password_changed_at':400},current)==0
 current=snapshot()
 assert race({'plus_recovery_codes':'["b"]'},current)==1
 assert update({'plus_totp_step':102},current)==0 # stale TOTP snapshot
 current=snapshot()
 assert update({'plus_totp_step':102,'password_changed_at':400,'plus_recovery_codes':'["c"]'},current)==1
 assert update({'plus_recovery_codes':'[]'},current)==0 # old set cannot overwrite rotation
 current=snapshot()
 assert race({'plus_totp_secret':'','plus_totp_step':0,'password_changed_at':500,'plus_recovery_codes':''},current)==1
 with sqlite3.connect(path) as db:
  assert db.execute('select plus_totp_secret,plus_totp_step,password_changed_at,flow,pwd,plus_recovery_codes from "user"').fetchone()==('',0,500,12345,'hash','')
 print('SQLite migration + CAS PASS: old rows default empty, 20 TOTP consumes=1, 20 recovery consumes=1, stale snapshot/rotation rejected, 20 resets=1, quota and password unchanged')
