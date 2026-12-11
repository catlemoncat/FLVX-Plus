from pathlib import Path
import re, sqlite3
root = Path(__file__).resolve().parents[1]
source = (root/'go-backend/internal/store/repo/plus_monitor_snapshot.go').read_text()
query = re.search(r'const plusMonitorSnapshotSQL = `([^`]+)`', source).group(1)
conn = sqlite3.connect(':memory:')
conn.executescript('''CREATE TABLE node(id INTEGER PRIMARY KEY,name TEXT,status INTEGER,is_remote INTEGER,created_time INTEGER);
CREATE TABLE node_metric(id INTEGER PRIMARY KEY,node_id INTEGER,timestamp INTEGER,cpu_usage REAL,mem_usage REAL,disk_usage REAL,tcp_conns INTEGER,udp_conns INTEGER);
CREATE INDEX idx_node_metric_node_time ON node_metric(node_id,timestamp);
INSERT INTO node VALUES(1,'A',1,0,10),(2,'B',1,0,20),(3,'C',0,0,30),(4,'remote',1,1,40);
INSERT INTO node_metric VALUES(1,1,100,10,20,30,1,2),(2,1,200,20,30,40,2,3),(3,1,200,90,95,99,5,7),(4,3,100,10,10,10,0,0),(5,4,100,99,99,99,99,99);''')
rows = conn.execute(query).fetchall()
assert rows == [(1,10,'A',1,200,90.0,95.0,99.0,5,7),(2,20,'B',1,0,-1,-1,-1,-1,-1),(3,30,'C',0,100,10.0,10.0,10.0,0,0)],rows
conn.execute('DELETE FROM node'); assert conn.execute(query).fetchall()==[]
print('SQLite actual query: latest timestamp/tie, missing metric, remote exclusion, empty list PASS')
