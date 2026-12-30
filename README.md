# Cortes Programados API

Reúne los cortes de luz programados que publican las distribuidoras de la República Dominicana (Edenorte, Edesur y Edeeste) y los sirve como JSON.

## Correr

Necesita Go 1.27 y Python 3 (para leer las tablas de los PDF).

```sh
pip install -r requirements.txt
go run .          # http://localhost:9000, consulta las fuentes al iniciar y cada 3 horas
go run . -once    # consulta las fuentes una vez y termina
go test ./...
```

Con Docker: `docker build -t cortes-api . && docker run -p 9000:9000 -v cortes:/data cortes-api`

| Variable | Por defecto | Uso |
| --- | --- | --- |
| `PORT` | `9000` | Puerto |
| `DB_PATH` | `cortes.db` | Archivo SQLite |
| `SCRAPE_EVERY` | `3h` | Tiempo entre consultas a las fuentes |
| `PYTHON` | `python3` | Intérprete con `pdfplumber` y `openpyxl` |

## Endpoints

- `GET /v1/outages`: cortes de hoy y los próximos 6 días. Filtros: `from`, `to` (`AAAA-MM-DD`, inclusive, máximo 31 días), `company`, `province` y `q` (sector, municipio o circuito, sin importar acentos).
- `GET /v1/sources`: última consulta a cada distribuidora y si funcionó.
- `GET /healthz`

## Fuentes

| Distribuidora | Qué publica | Estado |
| --- | --- | --- |
| Edenorte | Entrada semanal con PDF (antes, Excel) | Funciona |
| Edeeste | PDF semanal | Funciona. Algunas semanas publica una imagen, que no se puede leer |
| Edesur | Página con la semana en curso | Reconoce semanas sin trabajos. Falta soportar los días con cortes: no había ninguno publicado al escribirlo |

Si una distribuidora cambia su formato, su consulta falla, el error queda en el log y en `/v1/sources`, y se conservan los datos anteriores.
