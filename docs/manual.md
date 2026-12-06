# Manual de gamehost

Guía completa para instalar, abrir el panel interactivo (TUI) y administrar tus servidores de
Core Keeper, Project Zomboid y Don't Starve Together sin memorizar comandos.

## 1. Qué es y qué necesitas

`gamehost` es un gestor de servidores dedicados para terminal. Instala el servidor con SteamCMD,
lo arranca y lo para, archiva el mundo, edita los ajustes que leen los flags y te deja hacer todo
desde un panel con teclas.

Requisitos:

- Linux (usa grupos de procesos POSIX y `/proc`).
- SteamCMD en `~/.local/share/steamcmd` o en `PATH`. También puedes apuntarlo con
  `GAMEHOST_STEAMCMD=/ruta/a/steamcmd.sh`.
- Espacio en disco: Core Keeper ~600 MB, Project Zomboid ~4 GB, Don't Starve Together ~4,6 GB.
- Para Core Keeper, una sesión gráfica o `Xvfb`: algunas builds inicializan gráficos aunque usen
  `-batchmode`.

Los datos viven en `~/.local/share/gamehost` (o en `GAMEHOST_HOME`), nunca dentro del repositorio.

## 2. Instalar el programa

Desde el repositorio:

```bash
git clone https://github.com/SyberFoxx/gamehost.git
cd gamehost
make build          # deja el binario en bin/gamehost
./bin/gamehost doctor
```

`doctor` comprueba plataforma, permisos del directorio de datos, SteamCMD y pantalla. Si SteamCMD
no aparece:

```bash
mkdir -p ~/.local/share/steamcmd
curl -sqL https://steamcdn-a.akamaihd.net/client/installer/steamcmd_linux.tar.gz \
  | tar -xz -C ~/.local/share/steamcmd
```

Para tenerlo en el PATH:

```bash
install -m 755 bin/gamehost ~/.local/bin/gamehost
```

## 3. Abrir el TUI (lo principal)

```bash
gamehost
```

Sin argumentos y con una terminal real, abre el panel. Con una tubería o un redirect no abre:
imprime la ayuda y sale con código 2, para que un script o systemd nunca se queden esperando una
tecla.

Pantalla principal:

- `↑` `↓` (o `k` `j`): mover el cursor.
- `←` `→` (o `h` `l`): cambiar de instancia si tienes varias.
- `Enter`: ejecutar la acción o entrar en la pantalla.
- `n`: crear una instancia nueva.
- `r`: recargar el estado.
- `?`: mapa de teclas, con el comando equivalente.
- `Esc`: volver atrás.
- `q` o `Ctrl+C`: salir.

Acciones rápidas: `Start`, `Stop`, `Logs`, `Backup`.
Pantallas de instancia: `Details`, `Settings`, `Files`, `Admins`, `Backups`, `Systemd`.
Pantallas del sistema: `Environment`, `Web panel`, `New instance`, `Quit`.

Lo que hace cada pantalla:

| Pantalla | Qué hace | Comando equivalente |
| --- | --- | --- |
| New instance | asistente con validación; oculta los campos que el juego no usa | `create` |
| Details | configuración y estado de solo lectura | `show`, `status` |
| Settings | edita lo que leen los flags, incluida la memoria de Project Zomboid; exige servidor parado | `config` |
| Files | instala o actualiza con la salida de SteamCMD en vivo (`Esc` cancela) | `install`, `update` |
| Logs | últimas líneas y seguimiento en vivo; `G` vuelve al final, `n` cambia el tamaño | `logs -f`, `logs -n` |
| Backups | `b` archiva (pregunta retención), `Enter` restaura, `i` importa un mundo | `backup`, `restore`, `import-world` |
| Admins | `a` añade, `d` elimina; servidor parado | `admin add`, `admin remove` |
| Mods | Project Zomboid: `a` añade un mod, `w` un ítem del Workshop, `d` elimina | `mods add`, `mods remove` |
| Systemd | `i` instala unidades, `e` además habilita, `u` las quita, `a` edita rutas | `service install`, `service uninstall` |
| Environment | chequeos de `doctor` con la versión del binario | `doctor`, `version` |
| Web panel | panel en `127.0.0.1:8080` con la ventana de backup; `b` elige instancia a arrancar | `serve`, `serve --start` |

Las acciones destructivas (parar, actualizar, restaurar, importar, desinstalar, quitar admin)
piden confirmación.

Si ejecutas `gamehost` desde un script, `tmux` o systemd, usa los comandos; el TUI necesita una
terminal. `gamehost start` en primer plano tampoco abre TUI: el panel es dueño de la pantalla.

En primer plano, `Ctrl+C` o cerrar la ventana guardan el mundo y apagan el servidor. Con `--detach`
el servidor vive sin terminal y lo paras con `gamehost stop`.

## 4. Tu primer servidor

### Core Keeper

```bash
gamehost create partidita --max-players 4 --world-name "Partidita" --password "cambia-esto"
gamehost install partidita
gamehost start partidita --detach
gamehost status partidita     # muestra el game id para invitar
```

Los amigos entran con el **game id** de `status`. Flags útiles:

- `--port 27015`: conexión directa (necesita abrir el puerto); sin `--port` usa el relay de Steam.
- `--mode normal|hard|creative|casual` y `--seed`.
- `--game-id` para fijar un id concreto (15–28 caracteres sin `Y y x 0 O`).

#### Mods

El servidor dedicado carga los mods desde `CoreKeeperServer_Data/StreamingAssets/Mods/`: una carpeta
por mod, cada una con su `ModManifest.json`. gamehost administra esa carpeta:

```bash
gamehost mods add partidita ~/Descargas/core-lib.zip
gamehost mods list partidita
gamehost mods remove partidita CoreLib
```

`mods add` acepta un `.zip` —con `ModManifest.json` en la raíz o dentro de una única carpeta— o una
carpeta; el servidor tiene que estar parado y un mod que ya estaba se reemplaza en un solo paso. El
servidor y **todos** los jugadores tienen que tener los mismos mods y las mismas versiones: el dedicado
no les manda nada a los clientes. Un mod solo de cliente puede impedir que arranque el servidor y las
dependencias no se instalan solas: mirá la página del mod antes de agregarlo.

No hay búsqueda ni descarga automática porque la API de mod.io pide una clave de usuario y sin ella
responde `401`. Descargá el `.zip` desde <https://mod.io/g/corekeeper> y pasalo a `mods add`. En el TUI,
`Mods` lista, agrega con la ruta del archivo y quita; no muestra búsqueda ni actualizaciones porque el
juego no las tiene.

### Don't Starve Together

Offline (solo LAN, sin token), con cuevas:

```bash
gamehost create cueva --game dontstarvetogether --offline --caves \
  --max-players 4 --world-name "Noche de Búhos"
gamehost install cueva
gamehost start cueva --detach
```

Online (aparece en el navegador de servidores de Klei):

1. Entra en <https://accounts.klei.com> con Steam.
2. *Don't Starve Together → Servers → Add New Server*.
3. Copia el token (`pds-g^KU_...`).

```bash
gamehost create online --game dontstarvetogether --cluster-token 'pds-g^KU_...'
gamehost install online
gamehost start online --detach
```

`status` muestra el nombre del clúster que verán los jugadores. El token se guarda en
`cluster_token.txt` con permisos `0600` y nunca viaja en los argumentos del proceso; si lo pegas en
un chat, regenéralo después y actualízalo con:

```bash
gamehost config online --cluster-token 'nuevo-token'
```

Los archivos del clúster quedan en:

```text
data/gamehost/<instancia>/
├── cluster.ini            ajustes compartidos y, con --caves, la sección [SHARD]
├── cluster_token.txt      solo online, 0600
├── adminlist.txt          IDs KU_..., uno por línea
├── Master/server.ini      superficie (UDP 10999 por defecto)
└── Caves/server.ini       cuevas (UDP 11000, solo con --caves)
```

`gamehost` crea los ini **solo si faltan**. Después son tuyos y del servidor: no se reescriben.

### Project Zomboid

```bash
gamehost create zomboid --game projectzomboid --world-name base \
  --admin-password "cambia-esto"
gamehost install zomboid
gamehost start zomboid --detach
```

Los jugadores añaden la dirección y el puerto UDP en *Favorites*: `16261` de juego y `16262`
directo por defecto. El límite de jugadores y la contraseña de entrada viven en
`data/Server/base.ini`, que pertenece al servidor.

La memoria del servidor (el *heap* de la JVM) sí la maneja `gamehost`, y SIEMPRE queda guardada:
al crear la instancia se escribe el valor explícito (`8g` si no elegís otro), así `show` nunca
miente sobre cuánta RAM tiene el servidor.

```bash
gamehost create zomboid --game projectzomboid --admin-password "cambia-esto" --memory 4g
gamehost config zomboid --memory 6g     # con el servidor corriendo, lo reinicia
gamehost config zomboid --memory ""     # vuelve al valor del juego, 8g
```

Se aceptan megabytes o gigabytes (`4096m`, `6g`), con un mínimo de `512m`. El valor se escribe en
`files/ProjectZomboid64.json` antes de cada arranque, porque `update` repone el archivo original; el
resto de los argumentos de la JVM no se toca. En el TUI es el campo **Memory** del asistente y de
`Settings`, visible solo para Project Zomboid, y viene precargado con `8g`.

Cambiar el heap con el servidor corriendo lo valida primero y después lo reinicia: si el valor no
puede arrancar (menos de `512m`, más que la RAM total) se rechaza sin tocar el servidor. Los demás
flags de arranque (`--port`, `--admin-password`, etc.) siguen exigiendo el servidor parado.

Project Zomboid también puede guardar el mundo solo, en un intervalo que elijas:

```bash
gamehost config zomboid --autosave 15   # cada 15 minutos; 0 deja el valor del juego
```

`gamehost` escribe `SaveWorldEveryMinutes=` en `data/Server/<mundo>.ini` antes de cada arranque,
tocando solo esa línea. El ini aparece después del primer arranque, así que el intervalo se aplica
desde el segundo; un `config --autosave` con el servidor corriendo lo reinicia y lo aplica al
instante. En el TUI es el campo **Autosave**. Core Keeper y Don't Starve Together no aceptan este
flag: guardan cuando quieren.

Mods (solo Project Zomboid):

```bash
gamehost stop zomboid
gamehost mods add zomboid 2200148440 --workshop   # ítem del Workshop
gamehost mods add zomboid Hydrocraft             # id del mod (carpeta)
gamehost mods list zomboid
gamehost mods remove zomboid Hydrocraft
gamehost start zomboid --detach
```

`mods add` y `mods remove` solo reescriben las líneas `WorkshopItems=` y `Mods=` del ini; el resto
del archivo no se toca. Hacen falta con el servidor parado porque el ini pertenece al servidor. En
el TUI, la pantalla `Mods` ofrece lo mismo con `a`, `w` y `d`.

### Minecraft

Minecraft no se instala con SteamCMD: `gamehost` baja el servidor de Mojang, Paper o el loader que
elijas. Al crear la instancia elegís la versión de Minecraft y si el servidor lleva mods:

```bash
gamehost create mi-mundo --game minecraft --mc-version 1.21.4 --mc-publisher fabric
gamehost create mi-mundo --game minecraft --mc-version 1.20.1 --mc-publisher forge --mc-loader 47.3.0
gamehost create mi-mundo --game minecraft --mc-version 1.21.4 --mc-publisher vanilla
```

`--mc-publisher` acepta `vanilla`, `paper`, `fabric`, `neoforge` y `forge`. Solo los tres últimos
llevan mods; Paper lleva plugins, no mods. Si no fijás `--mc-loader`, se usa el build recomendado
(Forge) o el último estable (Fabric y NeoForge); el valor se valida contra los builds publicados.

El EULA siempre se muestra y su respuesta por defecto es sí, porque el servidor no arranca sin él.
`online-mode` también se pregunta: con `--online-mode=false` dejás entrar clientes sin cuenta, algo
que solo tiene sentido si el servidor no está expuesto a internet. El arranque es
`gamehost start mi-mundo --detach`; `gamehost show mi-mundo` imprime las rutas de archivos y datos.

Para jugar con amigos detrás de CGNAT usá ZeroTier: todos entran a la misma red y se conectan a la
IP de ZeroTier del host. Dejá `server-ip` vacío; el servidor escucha en todas las interfaces.

Mods (solo Fabric, Forge y NeoForge):

```bash
gamehost mods search mi-mundo jei            # qué hay para tu versión y loader
gamehost mods add mi-mundo jei               # baja el último release y sus dependencias
gamehost mods add mi-mundo ./mi-mod.jar      # un jar que ya tenés
gamehost mods add mi-mundo jei --version 15.2.0.27
gamehost mods list mi-mundo                  # archivo, id, versión, lado y estado
gamehost mods outdated mi-mundo              # qué tiene un build más nuevo publicado
gamehost mods remove mi-mundo jei.jar
```

`mods add` y `mods remove` piden el servidor parado. Un mod solo de cliente se rechaza con un
mensaje; uno que no declara lado se instala con aviso. `mods list --offline` no consulta Modrinth y
deja el lado como `unknown` en vez de inventarlo. En el TUI, la pantalla `Mods` muestra la misma
tabla: `a` agrega, `s` busca e instala, `u` revisa builds nuevos y `d` borra el jar
seleccionado. `mods outdated` no descarga ni borra nada: solo compara lo instalado con lo publicado
(último release y último build de cualquier canal), con una consulta por mod. El TUI hace ese
chequeo en segundo plano al abrir `Mods` y muestra `N update(s) available` debajo de la tabla, sin
bloquear la pantalla.

Para pasarle el modpack a un amigo:

```bash
gamehost mods pack ./mods --out ./pack --mc-version 1.20.1 --mc-publisher forge --loader 47.3.0
```

Genera un `.zip` (jars adentro, instalación manual) o un `.mrpack` (importable en Prism, ATLauncher
o Modrinth App). No es universal: MultiMC, CurseForge y el launcher oficial no leen `.mrpack`.
`--format both` escribe los dos en una sola corrida; el TUI ofrece la misma opción.

Para importar el pack de un amigo en un servidor ya creado:

```bash
gamehost mods import mi-mundo ./pack.mrpack
```

El import exige que la versión de Minecraft y el build del loader coincidan con el servidor. Verifica
cada jar contra su sha512, saltea los que ya están con el mismo hash y los que son solo de cliente,
y extrae `overrides/` (configs y jars locales) en la carpeta de datos. También aplica
`client-overrides/` para sus configs, pero saltea sus `mods/` (son de cliente) y lo informa;
`server-overrides/` gana al final. Un archivo que falla se informa y el resto sigue; el servidor
tiene que estar parado.

### Ajustes del servidor

```bash
gamehost config mi-mundo --max-players 10 --online-mode=false
gamehost config mi-mundo --property motd=Servidor de amigos --property view-distance=8
gamehost config mi-mundo --property simulation-distance=6
```

`--property` acepta cualquier clave de `server.properties` salvo las que maneja el driver
(`server-ip`, `server-port`, `max-players`, `online-mode`, `level-name`, `level-seed`), que tienen su
propio flag. Se guarda en la instancia y se mezcla en `server.properties` en cada arranque, sin tocar
las líneas que hayas escrito a mano. `view-distance` y `simulation-distance` van de 3 a 32. En el
TUI, `Settings` muestra máximo de jugadores, premium, puerto, memoria, MOTD, dificultad y las dos
distancias; el `--property` genérico es solo por consola.

### Whitelist y operadores

```bash
gamehost whitelist mi-mundo on
gamehost whitelist mi-mundo add Steve
gamehost ops mi-mundo add Steve --level 4
gamehost whitelist mi-mundo list
gamehost whitelist mi-mundo remove Steve
```

El servidor tiene que estar parado para editar los archivos. El UUID que se guarda depende de
`online-mode`: el de Mojang si es premium, o el offline derivado del nombre si no lo es. Al cambiar
`online-mode` con `config`, `gamehost` recalcula todos los UUID guardados para el modo nuevo antes
de guardar; si Mojang no conoce a un jugador, el cambio se aborta y los archivos quedan intactos.
En el TUI, `Players` lista las dos listas y permite agregar, borrar y prender o apagar la whitelist.

### Consola

Con el servidor corriendo:

```bash
gamehost cmd mi-mundo save-all
gamehost cmd mi-mundo "whitelist add Steve"
gamehost cmd mi-mundo "op Alex"
```

`cmd` manda una línea a la consola real del servidor y la respuesta aparece en `gamehost logs -f`.
`playit` y los comandos de administración funcionan igual que en la consola del juego. `whitelist` y
`ops` detectan si el servidor está corriendo: `whitelist remove`/`on`/`off` y `ops remove` usan la
consola; `whitelist add` con `online-mode=false` escribe el UUID offline en el archivo y manda
`whitelist reload` (la consola guardaría el UUID de Mojang y el jugador offline sería rechazado);
`ops add` con `online-mode=false` pide el servidor parado por la misma razón. Con el servidor parado
todo edita `whitelist.json` y `ops.json` con el UUID del modo. `--level` solo se puede usar parado,
porque el `op` de la consola siempre es nivel 4. En el TUI, `Console` muestra el log en vivo y un
campo para escribir el comando, con historial, y pide confirmación para comandos destructivos.

El backup previo a `update` y los backups programados ya no copian `libraries/` ni el caché
`.fabric/`: son cientos de megas que el instalador puede volver a bajar. El backup manual
(`gamehost backup`) sigue copiando todo el directorio de datos.

## 5. Qué es un shard y por qué existe

Un **shard** es una copia del mundo que corre en su propio proceso. Don't Starve Together separa
la superficie (`Master`) y las cuevas (`Caves`) en dos procesos porque cada una tiene su propia
generación, Lua y guardado; el juego no puede cargar ambas en un solo proceso de servidor.

Sin el shard de cuevas, el mundo funciona pero los portales que llevan al subsuelo se quedan
desactivados. Con `--caves`, `gamehost`:

- escribe `Caves/server.ini` con `is_master = false`;
- añade la sección `[SHARD]` a `cluster.ini` (una sola vez) con la clave compartida y el puerto
  interno `10888`;
- arranca un segundo proceso en el **mismo grupo de procesos** que el Master, en el puerto UDP
  siguiente (`11000` si el Master usa `10999`);
- para ambos con una sola señal (`stop`, `Ctrl+C`, systemd) y archiva los dos guardados en el
  mismo `backup`;
- si un shard muere sin que se lo pidan, apaga el otro y marca la instancia como `crashed`, en vez
  de dejar portales rotos.

Por eso `status` sigue mostrando un solo PID: es el líder del grupo. No hay que arrancar ni parar
Caves a mano.

## 6. Administración sin entrar al juego

### Admins

Core Keeper usa Steam ID64 en `Admins.json`:

```bash
gamehost admin add partidita 76561198012345678 --name "Ramsés"
gamehost admin add partidita 76561198012345679 --name "Amigo" --limited
gamehost admin list partidita
gamehost admin remove partidita 76561198012345679
```

Don't Starve Together usa el ID de Klei (`KU_...`) en `adminlist.txt`:

```bash
gamehost admin add cueva KU_QDNly1sC
gamehost admin list cueva
gamehost admin remove cueva KU_QDNly1sC
```

En el TUI: `Admins` → `a` para añadir, `d` para quitar. El servidor debe estar parado. En DST no
hay privilegios ni nombre visible; `--limited` se rechaza para no escribir un archivo que el juego
ignoraría.

### Backups y restore

```bash
gamehost backup partidita --keep 5
gamehost restore partidita 2026-11-06_17-25-41.tar.gz
gamehost import-world partidita ~/Descargas/mi-mundo.world.gzip
```

`backup`, `restore` e `import-world` exigen servidor parado. `restore` guarda antes los datos
actuales como `pre-restore_<fecha>.tar.gz`, así que siempre hay vuelta atrás.

### Programa backups automáticos

```bash
gamehost config partidita --backup-every 24h --backup-keep 7
```

El horario lo posee el supervisor del servidor, o sea el proceso que ya lo mantiene vivo: funciona
igual con `start --detach`, con el TUI y con la unidad systemd, sin ningún timer aparte. Cuando toca,
la ventana para el servidor, archiva `data/`, poda y lo vuelve a arrancar. Todo queda en el log de
esa corrida (`gamehost logs partidita -f`), así que se ve el archivo creado y cada backup viejo
borrado.

`--backup-every` y `--backup-keep` se pueden cambiar con el servidor corriendo: el supervisor relee
la instancia cada 30 segundos y toma el horario nuevo sin reiniciar. En el TUI, la pantalla
`Backups` muestra el horario y el último archivo, y `e` abre un formulario para cambiar intervalo y
retención.

La retención se aplica por clase: se guardan los `--backup-keep` archivos programados más nuevos y,
por separado, los `--backup-keep` de seguridad (`pre-update_*`, `pre-restore_*`, `pre-import_*`).
Una tanda de backups de seguridad nunca se lleva puesto un backup programado.

`gamehost service install` ya no escribe timer: si encuentra uno de una versión anterior lo
deshabilita y lo borra.

### Logs y estado

```bash
gamehost status partidita
gamehost logs partidita -n 200
gamehost logs partidita -f
```

Los logs se guardan en `logs/<fecha>.log`; se conservan los diez más recientes.

### Servicio systemd

```bash
gamehost service install partidita --enable
gamehost service uninstall partidita
```

Si el servidor necesita pantalla (Core Keeper), instala desde la sesión gráfica para que la unidad
herede `DISPLAY`, o usa `Xvfb`:

```bash
Xvfb :99 -screen 0 1280x720x24 &
DISPLAY=:99 gamehost service install partidita --enable
```

## 7. Panel web

```bash
gamehost serve                      # http://127.0.0.1:8080
gamehost serve --start partidita    # arranca la instancia al levantar el panel
```

Escucha solo en loopback y no tiene autenticación: si quieres acceso remoto, ponlo detrás de un
proxy inverso con autenticación. También existe el TUI → `Web panel`.

## 8. Actualizar servidores y el propio gamehost

```bash
gamehost update partidita     # archiva data/ y revalida con SteamCMD; parado
git pull && make build        # actualizar gamehost
```

`update` nunca toca un servidor en marcha y escribe
`backups/pre-update_<fecha>.tar.gz` antes de empezar.

## 9. Problemas frecuentes

| Síntoma | Causa | Solución |
| --- | --- | --- |
| `steamcmd not found` | no está en PATH | instálalo en `~/.local/share/steamcmd` o define `GAMEHOST_STEAMCMD` |
| `server is not installed` | falta `install` | `gamehost install <nombre>` |
| `instance is already running` | el servidor o un comando de datos tiene `run.lock` | espera o `gamehost stop <nombre>` |
| `backup`/`restore`/`update` se niegan | el servidor sigue vivo | páralo primero |
| DST sale con `127` y `libcurl-gnutls.so.4` | Fedora/Nobara no empaquetan esa variante | instala una build con gnutls en el loader |
| DST offline no arranca | puerto fuera de 10998–11018 | `gamehost config <nombre> --port 10999` |
| Caves no conecta | el puerto interno `10888` o los Steam `27018–27021` están ocupados | libera esos puertos |
| Core Keeper abre ventana | alguna build ignora `-batchmode` | usa sesión gráfica o `Xvfb` |
| El TUI no abre | stdin/stdout no son terminales | ejecútalo desde una terminal real |
| Amigos no entran a PZ | los puertos son UDP | abre `16261` y `16262` |

## 10. Dónde está cada cosa

```text
~/.local/share/gamehost/servers/<nombre>/
├── instance.json     configuración (0600: puede contener el token)
├── state.json        fase, pid, último código de salida
├── files/            instalación de SteamCMD
├── data/             mundo y datos del juego
├── logs/             un archivo por arranque, se conservan diez
├── backups/          archivos tar.gz y pre-restore_*.tar.gz
└── run.lock          cerrojo de la instancia
```

Para borrar una instancia por completo: `gamehost stop <nombre>` y elimina su carpeta de
`servers/`. No hay comando `delete` todavía; se hace a mano y con el servidor parado.

## 11. Seguridad

- `serve` escucha solo en `127.0.0.1`; no lo expongas sin autenticación.
- Los tokens y `instance.json` quedan en `0600`.
- El token no aparece en `ps`: se escribe en un archivo antes del arranque.
- Si un token se filtra, regenéralo en Klei y actualízalo con `gamehost config`.
- Los backups contienen el mundo y los archivos del clúster; trátalos como datos sensibles.
