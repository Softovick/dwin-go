# dwin-go

Go-инструментарий для дисплеев **DWIN DGUS II / T5L**: последовательный протокол,
декларативный компилятор прошивки, шрифты, изображения, графики, обновление по UART,
образы FAT32 для SD-карты и готовый рантайм демо.
[English version](README.md).

[![CI](https://github.com/softovick/dwin-go/actions/workflows/ci.yml/badge.svg)](https://github.com/softovick/dwin-go/actions/workflows/ci.yml)

## Возможности

| Область | Что внутри |
|---|---|
| Протокол | Кадры `5A A5`, команды `0x80–0x87`, опциональный CRC-16/MODBUS, типизированный доступ к VP, авто-выгрузка событий, опрос касаний, кривые, страницы, RTC, подсветка, flash |
| Прошивка | YAML → `DWIN_SET/`: `13.bin`, `14.bin`, `22.bin`, `T5LCFG.CFG`, библиотеки изображений и шрифтов |
| Виджеты | Все 28 display и 13 touch контролов из руководства T5L, каждое документированное поле; таблицы `spec/widgets.json` встроены через `//go:embed` |
| Шрифты | TTF → CP1251 8-бит и GB2312, общая базовая линия, точная ячейка; поддержка готовых библиотек |
| Изображения | PNG/JPEG → `DGUS_3` ICL, baseline JPEG, лестница качества, лимиты T5L1/T5L2, уменьшение иконок |
| Слот 256 КиБ | Вторая библиотека фона (`background_icl2` / `background_split`), автоматическое разбиение, переключение ICL в рантайме |
| Графики | 8 каналов реального времени, столбики через виджет basic-graphics |
| Обновление | UART-запись: заморозка GUI, полный `14.bin`, перезагрузка, страница обновления, keep_slots, перерисовка страницы, затем остальное с прогрессом на блок; FAT32 `.img` для ручного обновления с SD |
| Демо | Двуязычный проект RU/EN: значения, прогресс-бар, две живые кривые, ввод текста, системная страница, две библиотеки фона |

## Установка

```sh
go get github.com/softovick/dwin-go
# или из этого репозитория:
go build ./...
```

Нужен Go 1.25+. Внешние зависимости: `go.bug.st/serial`, `gopkg.in/yaml.v3`,
`golang.org/x/image` (растеризация TTF) и `golang.org/x/sys`.

## Быстрый старт

```go
d := dwin.New(transport)               // *serial.Transport или любой dwin.Transport
defer d.Close()
fmt.Println(d.Version())
fmt.Println(d.Resolution())
d.WriteVP(0x5001, []uint16{1234})
d.SetPage(1)
for _, ev := range d.PollEvents(500 * time.Millisecond) {
    fmt.Println(ev)
}
```

С последовательным портом:

```go
t, err := serial.Open("/dev/ttyUSB0", 115200)   // автопоиск: serial.FindOrFail
```

Сборка и прошивка проекта:

```sh
go run ./cmd/dwin build demo/project.yaml out # out/DWIN_SET, out/ui.json, out/lang.json, previews
go run ./cmd/dwin disk  out/DWIN_SET out/firmware.img --size 64
go run ./cmd/dwin push  demo/project.yaml -port COM3
```

`dwin push` замораживает GUI, сначала пишет полный `14.bin`, перезагружает панель и ждёт
ответа, затем показывает страницу обновления, пишет библиотеки из `keep_slots`, перерисовывает её и пишет
тач/init/шрифты/картинки, обновляя процент после каждого блока 32 КиБ.

## Демо

```sh
go run demo/build.go --image             # прошивка + образ флешки
go run ./cmd/dwin-demo --port COM3       # значения, язык, кривые, ввод
```

`dwin-demo` читает `out/ui.json` и `out/lang.json`, переключает библиотеку фона при смене
страницы и шлёт значения и кривые по UART. Демо самодостаточно (YAML, TTF, фоны) и
использует две библиотеки фона, чтобы проверить обход лимита слота 256 КиБ.

`dwin disk` по умолчанию пропускает `T5LCFG.CFG`: тайминги LCD и байты тач-контроллера принадлежат панели. `--with-cfg` используйте только если проект патчил вендорный `libraries.cfg_base`, снятый с этой панели.

## Релизы

Каждый тег собирает GitHub Release: пакет/бинарники, `firmware.img.gz` (`gunzip` перед записью) и `DWIN_SET.zip` для
демо-панели 480×320 T5L1, а также архив демо. В образе лежит CFG этой панели; для другого
дисплея замените его вендорным CFG.

## Документация

* [Протокол](docs/ru/protocol.md)
* [Двоичные форматы](docs/ru/data-formats.md)
* [YAML, шрифты, изображения, обновление, графики](docs/ru/compiler.md)
* [Все виджеты и поля](docs/ru/widgets.md)
* [Порядок обновления по UART и восстановление](docs/ru/update.md)
* [Заметки по железу](docs/ru/hardware.md)
* [Разработка](docs/ru/development.md)
* English documentation: [docs/en](docs/en)

## Тесты

```sh
go test ./...
go vet ./...
```

Покрыты CRC/кадры, каждая запись виджета, побайтовое равенство generic и typed путей,
вывод компилятора, генерация шрифтов/изображений, разбиение фона, структура FAT32 и
порядок/прогресс обновления по UART.

## Лицензия

MIT OR Apache-2.0.
