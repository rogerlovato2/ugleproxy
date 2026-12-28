package main

import "golang.org/x/sys/unix"

// Só para desenvolver e testar no Mac.
const (
	lerTermios    = unix.TIOCGETA
	gravarTermios = unix.TIOCSETA
)
