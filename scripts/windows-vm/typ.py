import socket, sys, time
m = {' ':'spc','-':'minus','=':'equal','/':'slash','.':'dot',',':'comma',';':'semicolon','\\':'backslash','\n':'ret','\'':'apostrophe','[':'bracket_left',']':'bracket_right'}
sh = {'_':'minus','(':'9',')':'0','"':'apostrophe','$':'4','{':'bracket_left','}':'bracket_right','|':'backslash',':':'semicolon','>':'dot','<':'comma','*':'8','&':'7','!':'1','?':'slash','+':'equal'}
s = socket.create_connection(("127.0.0.1", 4444), timeout=10); time.sleep(0.3); s.recv(65536)
def send(k):
    s.sendall(("sendkey %s\n" % k).encode()); time.sleep(0.08)
for arg in sys.argv[1:]:
    if arg.startswith('sleep:'): time.sleep(float(arg[6:])); continue
    if arg.startswith('key:'): send(arg[4:]); continue
    if arg.startswith('shot:'):
        s.sendall(("screendump %s -f png\n" % arg[5:]).encode()); time.sleep(1); continue
    for ch in arg:
        if ch in sh: send('shift-' + sh[ch])
        elif ch.isupper(): send('shift-' + ch.lower())
        elif ch in m: send(m[ch])
        else: send(ch)
try: s.recv(65536)
except Exception: pass
s.close()
