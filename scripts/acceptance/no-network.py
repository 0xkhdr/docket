#!/usr/bin/env python3
"""Run an acceptance command and its children without access to sockets."""

import ctypes as c
import errno
import os
import socket
import stat
import sys

if len(sys.argv) < 2:
    raise SystemExit("usage: no-network.py COMMAND [ARG ...]")

for entry in os.listdir("/proc/self/fd"):
    fd = int(entry)
    try:
        if stat.S_ISSOCK(os.fstat(fd).st_mode):
            raise SystemExit(f"refusing inherited socket fd {fd}")
    except OSError as exc:
        if exc.errno != errno.EBADF:
            raise

lib = c.CDLL("libseccomp.so.2")
lib.seccomp_init.argtypes = [c.c_uint32]
lib.seccomp_init.restype = c.c_void_p
lib.seccomp_syscall_resolve_name.argtypes = [c.c_char_p]
lib.seccomp_rule_add.argtypes = [c.c_void_p, c.c_uint32, c.c_int, c.c_uint]
lib.seccomp_load.argtypes = [c.c_void_p]
lib.seccomp_release.argtypes = [c.c_void_p]
ctx = lib.seccomp_init(0x7FFF0000)  # SCMP_ACT_ALLOW
if not ctx:
    raise SystemExit("seccomp initialization failed")
for name in (b"socket", b"socketpair", b"io_uring_setup"):
    nr = lib.seccomp_syscall_resolve_name(name)
    if nr < 0 or lib.seccomp_rule_add(ctx, 0x00050000 | errno.EPERM, nr, 0):
        raise SystemExit(f"cannot deny {name.decode()}")
if lib.seccomp_load(ctx):
    raise SystemExit("seccomp load failed")
lib.seccomp_release(ctx)

for family in (socket.AF_INET, socket.AF_INET6, socket.AF_UNIX):
    try:
        with socket.socket(family):
            raise SystemExit(f"socket family {family} was not blocked")
    except OSError as exc:
        if exc.errno != errno.EPERM:
            raise
print("seccomp active: IPv4, IPv6, and Unix socket probes denied", file=sys.stderr)
os.execvp(sys.argv[1], sys.argv[1:])
