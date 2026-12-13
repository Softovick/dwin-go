# Разработка

## Структура

```
dwin/                    протокол, транспорт, клиент, значения, поиск порта, screens
dwin/adv/               YAML-компилятор: records, display, touch, ICL, fonts, cfg, build,
                         image, charts, disk, preview
spec/widgets.json        таблицы полей всех 28+13 контролов (//go:embed)
cmd/dwin/                CLI: build, push, disk, info, read, write, page, events, upload
cmd/dwin-demo/           готовый рантайм демо (UART, ui.json, lang.json)
demo/                    самостоятельный проект, ассеты, помощник сборки
examples/                небольшие программы по возможностям
docs/                    техническая документация на английском и русском
```

## Команды

```sh
go test ./...
go vet ./...
go build ./...
go run ./cmd/dwin build demo/project.yaml out
go run ./cmd/dwin disk  out/DWIN_SET out/firmware.img --size 64
go run ./cmd/dwin push  demo/project.yaml -port COM3
go run demo/build.go --image
go run ./cmd/dwin-demo --lang-file out/lang.json --ui-file out/ui.json --port COM3
```

## Добавление или изменение виджета

1. Обновите `spec/widgets.json` (смещения, длина, вид поля).
2. Добавьте дружественный псевдоним или вычисляемое поле в `dwin/adv/record.go`.
3. Добавьте тест на длину записи и интересные байты.
4. Пересоберите демо и проверьте на реальном дисплее.

Все три реализации используют одну схему `widgets.json`, поэтому контрол добавляется один
раз и переносится механически. Файл встраивается в бинарник через `spec/spec.go`.

## Побайтовая идентичность

`display.go` / `touch.go` — ручные конструкторы, которыми пользуется демо. Общий упаковщик
в `record.go` читает те же таблицы; `spec_test.go` держит оба пути побайтово одинаковыми
для частых виджетов. Порты Python и Rust должны выдавать те же `13.bin`, `14.bin`,
`22.bin`, `T5LCFG.CFG` и шрифты; отличаются только JPEG-кодировщик и растеризатор TTF
(подходит любой корректный baseline JPEG / точная ячейка глифа).

## Железо

Эталонная панель — 320×480 T5L1 с `GUI V65 / OS V22`, холст 480×320 при `direction: 90`,
порт `COM3`/`/dev/ttyUSB0`, 115200. Измеренные особенности — в `hardware.md` и документе
протокола. Проверяйте экран обновления на реальном дисплее: панель без видимого прогресса —
это баг.
