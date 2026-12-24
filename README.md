# file-collector

Primer esqueleto para leer archivos tabulares delimitados desde disco.

Por ahora hace solo esto:

- carga configuracion YAML con `inputs`
- recorre un archivo o directorio
- detecta delimitador comun (`;`, `,`, tab, `|`)
- lee header y filas
- soporta tipos explicitos por columna con fallback por inferencia
- reporta metadatos basicos por archivo
- reporta filas mal formadas y errores de parseo para columnas tipadas
- soporta destinos TimescaleDB declarados en YAML por input

Ejemplo:

```bash
go run ./cmd/file-collector read --path /ruta/a/Power --glob '*power.txt'
```

Ejemplo de configuracion:

```yaml
inputs:
  - name: ac_power
    directory: /media/operadorua/ALMACENAMIENTO/ATAMOSTEC2/Data/CDAQ2/Power
    mode: latest
    timestamp_column: TimeStamp
    delimiter: ";"
    decimal_comma: true
    include:
      - "*_ACpower.txt"
    storage:
      outputs:
        - name: local_timescale
          type: timescaledb
          enabled: true
          timescaledb:
            host_env: TIMESCALE_HOST_LOCAL
            port_env: TIMESCALE_PORT_LOCAL
            user_env: TIMESCALE_USER_LOCAL
            password_env: TIMESCALE_PASSWORD_LOCAL
            database_env: TIMESCALE_DB_LOCAL
            schema: ua
            table: cdaq2_ac_power
            sslmode: disable
            batch_size: 5000

  - name: dc_power
    directory: /media/operadorua/ALMACENAMIENTO/ATAMOSTEC2/Data/CDAQ2/Power
    mode: latest
    timestamp_column: TimeStamp
    delimiter: ";"
    decimal_comma: true
    include:
      - "*_DCpower.txt"
    storage:
      outputs:
        - name: local_timescale
          type: timescaledb
          enabled: true
          timescaledb:
            host_env: TIMESCALE_HOST_LOCAL
            port_env: TIMESCALE_PORT_LOCAL
            user_env: TIMESCALE_USER_LOCAL
            password_env: TIMESCALE_PASSWORD_LOCAL
            database_env: TIMESCALE_DB_LOCAL
            schema: ua
            table: cdaq2_dc_power
            sslmode: disable
            batch_size: 5000
```

Para archivos que traen fecha y hora separadas, se puede construir el timestamp con:

```yaml
timestamp_column: ts
timestamp_source_columns:
  - Date
  - time
timestamp_layouts:
  - "02.01.2006 15:04:05"
```

En ese caso el collector:

- concatena las columnas fuente con espacio
- parsea el timestamp usando `timestamp_layouts`
- inserta `ts` como marca de tiempo
- no persiste las columnas fuente del timestamp

`mode` soporta por ahora:

- `all`: procesa todos los archivos matcheados
- `latest`: procesa solo el archivo con `mtime` más reciente
- `last_n_files`: procesa los `N` archivos con `mtime` más reciente usando `last_n_files`
- `growing_file`: procesa solo el archivo mas reciente, persiste estado de lectura y retoma desde el ultimo offset confirmado
- `new_files`: procesa solo los archivos que esa salida todavía no leyó, del más antiguo al más nuevo (ver más abajo)

Para archivos historicos acumulativos tipo `CR1000X`, se puede usar:

```yaml
inputs:
  - name: meteo_psda
    directory: /ruta/a/Radiometria
    mode: growing_file
    replay_lines: 5
    state_directory: /var/lib/atamostec/file-collector/state
    timestamp_column: TIMESTAMP
    include:
      - "CRx_22568_Meteo.dat"
```

En `growing_file` el collector:

- guarda estado por `input + tabla destino`
- retoma desde el ultimo `offset` confirmado despues de `commit`
- reprocesa por defecto las ultimas `5` filas para tolerar cortes breves
- si el archivo no cambio, no lo relee
- si el archivo se achica o cambia de nombre, reinicia desde el comienzo

### `new_files`

Para directorios que reciben un archivo nuevo por medición o por día (curvas I-V en XML, archivos diarios), sin releer en cada corrida los que ya se escribieron:

```yaml
inputs:
  - name: curvas_iv
    directory: /ruta/a/curves
    file_type: xml
    mode: new_files
    state_directory: /var/lib/atamostec/file-collector/state   # obligatorio en este modo
    modified_since: "2026-12-21"   # opcional: ignora los archivos modificados antes
    include:
      - "*.xml"
```

En `new_files` el collector:

- guarda, por `input + tabla destino`, el nombre, el tamaño y la fecha de modificación de cada archivo escrito (`<hash>.files.json` en `state_directory`, junto al estado de `growing_file`);
- lee los archivos nuevos y los que cambiaron de tamaño o de fecha (un archivo reescrito se vuelve a leer), del más antiguo al más nuevo;
- registra sin leerlos los archivos vacíos: si después se escriben, cambian de tamaño y se leen;
- no marca un archivo que falló: se reintenta en la corrida siguiente;
- carga el estado en memoria al empezar y lo guarda completo cada 30 segundos y al terminar, en un archivo temporal que reemplaza al anterior con `rename`, así que un corte deja el estado anterior o el nuevo, nunca uno a medias; lo leído desde el último guardado se vuelve a leer;
- borra del estado los archivos que ya no están en el directorio o que quedaron antes de `modified_since`;
- si no hay nada nuevo, no se conecta a la base.

Perder el archivo de estado no pierde datos: la corrida siguiente vuelve a leer todos los archivos (desde `modified_since`, si está), y la salida decide qué hacer con las filas repetidas (`on_conflict` en `timescaledb`; `postgres_readings` no toca las filas sin cambios). Por eso conviene `modified_since` al pasar a este modo un directorio cuya historia ya está cargada. Como referencia, con 117 000 archivos y su estado completo, una corrida sin archivos nuevos tarda ~0,6 s y el estado ocupa ~8,5 MB.

**Ultima linea incompleta**: el archivo mas reciente de cada corrida (el que puede seguir creciendo o estar descargandose, p. ej. por `lftp ... get -c`) no se lee hasta su ultimo `\n`: una linea sin salto de linea final se deja sin consumir y se toma completa en una corrida posterior (se registra como `skipped_row ... unterminated last line held`). Asi `on_conflict: do_nothing` no puede dejar un valor truncado para siempre. Los archivos anteriores (cerrados) se leen completos.

`storage.outputs` soporta por ahora:

- `timescaledb`: destino PostgreSQL/TimescaleDB con valores directos o vía variables de entorno
- `postgres_readings`: tabla PostgreSQL genérica de lecturas (ver más abajo)

`write` escribe en todas las salidas habilitadas de la entrada, en el orden del archivo. Cada salida guarda su propio estado de `growing_file`: si una falla, las demás se escriben igual y la que falló retoma desde su último punto confirmado en la corrida siguiente.

### Salida `postgres_readings`

Escribe una fila por línea (por archivo en XML) en una tabla con el diseño de [`sql/readings/readings.sql`](sql/readings/readings.sql): clave `(source, plant, device, subdevice, ts, record_key)` y los valores en `payload` (JSONB). Al arrancar revisa que la tabla cumpla ese contrato y, si no, la salida falla con un mensaje que dice qué falta. La tabla puede estar particionada.

```yaml
inputs:
  - name: meteo
    # ... lectura igual que con timescaledb ...
    readings:
      source: meteo            # obligatorio: flujo de datos
      plant: site_a            # obligatorio
      device: logger_1         # opcional; por defecto, el nombre del archivo
      subdevice_column: addr   # opcional: columna (o campo XML) cuyo valor es el subdevice; por defecto ''
      record_key: line_number  # opcional: "" (una fila por timestamp) o line_number
      raw: true                # opcional: guarda la línea original en raw (no en XML)
    storage:
      outputs:
        - name: readings
          type: postgres_readings
          enabled: true
          postgres_readings:
            host_env: PG_HOST
            port_env: PG_PORT
            user_env: PG_USER
            password_env: PG_PASSWORD
            database_env: PG_DB
            schema: bronze       # por defecto bronze
            table: readings      # por defecto readings
            batch_size: 1000     # por defecto 1000
```

Cada fila lleva:

- `payload.fields`: todas las columnas con nombre salvo el timestamp y las columnas de las que se arma, con los nombres del archivo. Los números van como números JSON (los enteros como enteros); NaN e infinitos, como `"NaN"`, `"Infinity"` y `"-Infinity"`; un valor que no se puede leer con su tipo queda como texto, y las columnas `json`/`jsonb`, como JSON.
- `payload.meta`: `{"file": <nombre del archivo>, "line": <número de línea>}`.
- `protocol`: `file`. `collector_version`: la versión del binario. `tags` y `map_hash` quedan en NULL.

Si llega de nuevo una fila con la misma clave y el mismo contenido (líneas que se repasan con `replay_lines`, archivos que se vuelven a leer con `latest` o `last_n_files`), no se toca. Si cambió, se reemplaza y su `ingested_at` se actualiza.

Adicionalmente, cada `input` puede exportar el ultimo valor procesado como metricas Prometheus usando el `textfile collector` de `node_exporter`:

```yaml
inputs:
  - name: psda__meteo_6857
    directory: /mnt/ALMACENAMIENTO/ATAMOSTEC/Data/Radiometria
    mode: growing_file
    timestamp_column: ts
    timestamp_source_columns:
      - TIMESTAMP
    timestamp_layouts:
      - "2006-01-02 15:04:05"
    include:
      - "CRx_6857_Meteo.dat"
    prometheus_textfile:
      enabled: true
      directory: /var/lib/node_exporter/textfile_collector
      file_name: psda__meteo_6857.prom
      metrics:
        - name: atamostec_radiometry_dni_avg_watts_per_square_meter
          help: Latest DNI average from file-collector.
          value_column: DNI_Avg
          labels:
            plant: psda
            filename: CRx_6857_Meteo.dat
          timestamp_metric_name: atamostec_radiometry_sample_timestamp_seconds
          timestamp_metric_help: Timestamp of the latest source sample.
```

En ese modo el collector:

- toma la ultima fila procesada exitosamente del `input`
- reconstruye el archivo `.prom` completo en cada refresh
- reemplaza el archivo de forma atomica, sin `append`
- deja desaparecer metricas obsoletas simplemente dejando de escribirlas

Opciones relevantes de `timescaledb`:

- `on_conflict`: `do_update` o `do_nothing`. **Por defecto es `do_update`**, que reescribe todas las columnas de cada fila existente sin comparar (con `last_n_files` y archivos diarios eso reescribe en cada ciclo todas las filas de los archivos leidos). Para archivos de logger que solo crecen usar `do_nothing`: los reintentos siguen siendo idempotentes y no se reescribe nada.
- `batch_size`: techo de filas por `INSERT ... VALUES ... ON CONFLICT ...`. El collector lo reduce automaticamente si hace falta para no superar el limite de parametros de PostgreSQL. Default: `5000`

Comportamientos por defecto del writer:

- columnas presentes en el archivo pero ausentes en la tabla se omiten y se informan en logs
- columnas presentes en la tabla pero ausentes en el archivo quedan en `NULL` si la tabla no define otro default
- valores `NaN` se convierten a `NULL`

## Pruebas

```bash
go vet ./...
go test ./...
```

`cmd/file-collector/e2e_test.go` compila el binario y corre `write` como lo hace el timer, contra archivos en un directorio temporal y un PostgreSQL real, y revisa las filas. Cubre tres casos tomados de configs de produccion:

- radiometria (`growing_file`, cabecera TOA5, `NAN` del logger, ultima linea incompleta, reanudacion desde el estado y metricas de Prometheus);
- PVStand (`last_n_files`, timestamp de dos columnas, `on_conflict: do_nothing` sin reescribir filas);
- WebdynSun (`.csv.gz`, direccion y tipo de inversor por bloque).

Se omiten si `FILE_COLLECTOR_E2E_PG` no apunta a un PostgreSQL:

```bash
docker run -d --rm --name fc-e2e-pg -e POSTGRES_PASSWORD=e2e -p 127.0.0.1:55433:5432 postgres:17.9
FILE_COLLECTOR_E2E_PG=postgres://postgres:e2e@127.0.0.1:55433/postgres go test ./cmd/file-collector
docker stop fc-e2e-pg
```

El CI levanta PostgreSQL como servicio y publica la cobertura combinada (pruebas y binario) en el resumen del job.

## License

MIT. See [LICENSE](LICENSE).
