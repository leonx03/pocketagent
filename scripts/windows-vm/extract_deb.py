import sys, tarfile, io
data = open(sys.argv[1], 'rb').read()
assert data[:8] == b'!<arch>\n'
i = 8
while i < len(data):
    name = data[i:i+16].decode().strip(); size = int(data[i+48:i+58]); body = data[i+60:i+60+size]
    if name.startswith('data.tar'):
        t = tarfile.open(fileobj=io.BytesIO(body))
        for m in t.getmembers():
            if m.name.endswith('OVMF_VARS_4M.fd'):
                open(sys.argv[2], 'wb').write(t.extractfile(m).read()); print('ok', m.name, m.size)
    i += 60 + size + (size % 2)
