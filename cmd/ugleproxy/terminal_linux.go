package main

import "golang.org/x/sys/unix"

const (
	lerTermios    = unix.TCGETS
	gravarTermios = unix.TCSETS
)
