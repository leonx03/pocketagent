import socket, sys, time
cmds = sys.argv[1:]
s = socket.create_connection(("127.0.0.1", 4444), timeout=10)
time.sleep(0.3); s.recv(65536)
for c in cmds:
    if c.startswith("sleep:"):
        time.sleep(float(c[6:])); continue
    s.sendall((c + "\n").encode()); time.sleep(0.4)
    try: print(s.recv(65536).decode(errors="replace"))
    except socket.timeout: pass
s.close()
