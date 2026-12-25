package main

func gateway(index int) string                        { return "" }
func octets(index int) (uint64, uint64, bool)         { return 0, 0, false }
func adapter(index int) (string, string)              { return "其他网卡", "" }
func wifi(index int, reconnect string) (string, bool) { return "", false }

func echo() int { return -2 }
