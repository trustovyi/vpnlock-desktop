package main

import (
	"errors"
	"os"
)

// Тексты системного диалога переноса (как в LetsMove).
const (
	moveTitle  = "Переместить в папку «Программы»?"
	moveInfo   = "System Kill Switch может сам переместиться в папку «Программы». Защита и её автозапуск после перезагрузки работают только оттуда."
	moveOK     = "Переместить"
	moveCancel = "Не перемещать"
	moveHint   = "Чтобы включить защиту, перенесите System Kill Switch в папку «Программы»."
)

// offerMove спрашивает системным диалогом и переносит приложение в /Applications.
// При успехе процесс завершается (копия из «Программ» запускается заново);
// возвращает declined, если пользователь отказался, и ошибку переноса.
func offerMove() (declined bool, err error) {
	if !mustMove() {
		return false, nil
	}
	info := moveInfo
	if _, err := os.Stat(moveTarget()); err == nil {
		info += "\n\nКопия, которая уже есть в «Программах», будет заменена."
	}
	if !nativeAlert(moveTitle, info, moveOK, moveCancel) {
		return true, nil
	}
	if err := moveAndRelaunch(); err != nil {
		if errors.Is(err, errMoveCancelled) {
			return true, nil
		}
		nativeAlert("Не удалось переместить System Kill Switch", err.Error(), "ОК", "")
		return false, err
	}
	// Не app.Quit(): из обработчика Fyne он блокирует главный поток, а перезапуск ждёт
	// выхода процесса. Окну сохранять нечего — защита живёт в ядре.
	os.Exit(0)
	return false, nil
}

// offerMoveFromUI — то же по кнопке «Включить»: без переноса защиту не включаем.
func (u *ui) offerMoveFromUI() {
	declined, err := offerMove()
	switch {
	case err != nil:
		u.coreError = "Не удалось перенести в «Программы»: " + err.Error()
	case declined && !u.running():
		u.coreError = moveHint
	}
	u.render()
}
