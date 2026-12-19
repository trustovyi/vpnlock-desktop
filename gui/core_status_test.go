package main

import (
	"errors"
	"testing"
)

func TestShowFailedAddressCheck(t *testing.T) {
	s := Status{Checks: []Check{
		{Name: "Разрешённые IP на месте (1)", Detail: "нет в правилах: 192.0.2.10"},
		{Name: "Включится после перезагрузки"},
	}}
	if got := s.checkError([]string{"192.0.2.10"}); got != "Нет разрешения для адреса сервера лицензий 192.0.2.10" {
		t.Fatal(got)
	}
	if got := coreOperationError(errors.New("exit 1"), "правила применились неправильно"); got != "Ядро не завершило операцию" {
		t.Fatal(got)
	}
}
