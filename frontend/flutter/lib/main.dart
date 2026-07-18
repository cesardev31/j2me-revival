import 'dart:async';
import 'dart:convert';
import 'dart:ffi' as ffi;
import 'dart:io';
import 'dart:ui' as ui;

import 'package:ffi/ffi.dart';
import 'package:file_selector/file_selector.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

const frameWidth = 240;
const frameHeight = 320;

typedef _OpenNative = ffi.Uint64 Function(ffi.Pointer<ffi.Char>);
typedef _OpenDart = int Function(ffi.Pointer<ffi.Char>);
typedef _StartNative = ffi.Int32 Function(ffi.Uint64);
typedef _StartDart = int Function(int);
typedef _FrameNative = ffi.Int32 Function(
  ffi.Uint64,
  ffi.Pointer<ffi.Uint8>,
  ffi.Uint64,
);
typedef _FrameDart = int Function(int, ffi.Pointer<ffi.Uint8>, int);
typedef _CloseNative = ffi.Int32 Function(ffi.Uint64);
typedef _CloseDart = int Function(int);
typedef _KeyNative = ffi.Int32 Function(ffi.Uint64, ffi.Int32, ffi.Int32);
typedef _KeyDart = int Function(int, int, int);
typedef _InspectNative = ffi.Int32 Function(
  ffi.Pointer<ffi.Char>,
  ffi.Pointer<ffi.Char>,
  ffi.Uint64,
);
typedef _InspectDart = int Function(
  ffi.Pointer<ffi.Char>,
  ffi.Pointer<ffi.Char>,
  int,
);
typedef _IconNative = ffi.Int32 Function(
  ffi.Pointer<ffi.Char>,
  ffi.Pointer<ffi.Uint8>,
  ffi.Uint64,
);
typedef _IconDart = int Function(
  ffi.Pointer<ffi.Char>,
  ffi.Pointer<ffi.Uint8>,
  int,
);

class GameEntry {
  const GameEntry({
    required this.path,
    required this.name,
    this.vendor = '',
    this.version = '',
    this.icon,
    this.isValid = true,
  });

  final String path;
  final String name;
  final String vendor;
  final String version;
  final Uint8List? icon;
  final bool isValid;
}

class EngineBridge {
  EngineBridge() {
    _library = _openLibrary();
    _open = _library.lookupFunction<_OpenNative, _OpenDart>('J2ME_Open');
    _start = _library.lookupFunction<_StartNative, _StartDart>('J2ME_Start');
    _frame = _library.lookupFunction<_FrameNative, _FrameDart>('J2ME_Frame');
    _close = _library.lookupFunction<_CloseNative, _CloseDart>('J2ME_Close');
    _key = _library.lookupFunction<_KeyNative, _KeyDart>('J2ME_Key');
    _inspect =
        _library.lookupFunction<_InspectNative, _InspectDart>('J2ME_Inspect');
    _icon = _library.lookupFunction<_IconNative, _IconDart>('J2ME_Icon');
  }

  late final ffi.DynamicLibrary _library;
  late final _OpenDart _open;
  late final _StartDart _start;
  late final _FrameDart _frame;
  late final _CloseDart _close;
  late final _KeyDart _key;
  late final _InspectDart _inspect;
  late final _IconDart _icon;

  static ffi.DynamicLibrary _openLibrary() {
    if (!Platform.isLinux) {
      throw UnsupportedError('Esta compilación solo incluye el puente Linux.');
    }
    final executableDirectory = File(Platform.resolvedExecutable).parent.path;
    final candidates = <String>[
      '$executableDirectory/lib/libj2me_ffi.so',
      '${Directory.current.path}/libj2me_ffi.so',
    ];
    for (final candidate in candidates) {
      if (File(candidate).existsSync()) {
        return ffi.DynamicLibrary.open(candidate);
      }
    }
    throw StateError(
      'No se encontró libj2me_ffi.so. Rutas revisadas: '
      '${candidates.join(', ')}',
    );
  }

  int open(String path) => _withPath(path, (pointer) => _open(pointer));
  int start(int handle) => _start(handle);
  int close(int handle) => _close(handle);
  int key(int handle, int key, bool pressed) =>
      _key(handle, key, pressed ? 1 : 0);

  GameEntry inspectGame(String path) {
    return _withPath(path, (pathPointer) {
      final metadataLength = _inspect(pathPointer, ffi.nullptr, 0);
      if (metadataLength < 0) {
        throw const FormatException('El JAR no tiene un MIDlet válido.');
      }
      final metadataBuffer = calloc<ffi.Char>(metadataLength + 1);
      try {
        if (_inspect(pathPointer, metadataBuffer, metadataLength + 1) < 0) {
          throw const FormatException('No se pudo leer el manifiesto del JAR.');
        }
        final metadata = jsonDecode(
          metadataBuffer.cast<Utf8>().toDartString(),
        ) as Map<String, dynamic>;
        Uint8List? icon;
        final iconLength = _icon(pathPointer, ffi.nullptr, 0);
        if (iconLength > 0) {
          final iconBuffer = calloc<ffi.Uint8>(iconLength);
          try {
            if (_icon(pathPointer, iconBuffer, iconLength) >= 0) {
              icon = Uint8List.fromList(iconBuffer.asTypedList(iconLength));
            }
          } finally {
            calloc.free(iconBuffer);
          }
        }
        return GameEntry(
          path: path,
          name: (metadata['name'] as String?)?.trim().isNotEmpty == true
              ? metadata['name'] as String
              : _fileName(path),
          vendor: metadata['vendor'] as String? ?? '',
          version: metadata['version'] as String? ?? '',
          icon: icon,
        );
      } finally {
        calloc.free(metadataBuffer);
      }
    });
  }

  Uint8List frame(int handle) {
    final pointer = calloc<ffi.Uint8>(frameWidth * frameHeight * 4);
    try {
      if (_frame(handle, pointer, frameWidth * frameHeight * 4) < 0) {
        throw StateError('El motor no pudo generar el frame.');
      }
      return Uint8List.fromList(
        pointer.asTypedList(frameWidth * frameHeight * 4),
      );
    } finally {
      calloc.free(pointer);
    }
  }

  T _withPath<T>(String path, T Function(ffi.Pointer<ffi.Char>) callback) {
    final pointer = path.toNativeUtf8();
    try {
      return callback(pointer.cast());
    } finally {
      calloc.free(pointer);
    }
  }
}

class GameLibraryPage extends StatefulWidget {
  const GameLibraryPage({super.key});

  @override
  State<GameLibraryPage> createState() => _GameLibraryPageState();
}

class _GameLibraryPageState extends State<GameLibraryPage> {
  static final Map<LogicalKeyboardKey, int> _keyboardMap = {
    LogicalKeyboardKey.digit0: 1,
    LogicalKeyboardKey.numpad0: 1,
    LogicalKeyboardKey.digit1: 2,
    LogicalKeyboardKey.numpad1: 2,
    LogicalKeyboardKey.digit2: 3,
    LogicalKeyboardKey.numpad2: 3,
    LogicalKeyboardKey.digit3: 4,
    LogicalKeyboardKey.numpad3: 4,
    LogicalKeyboardKey.digit4: 5,
    LogicalKeyboardKey.numpad4: 5,
    LogicalKeyboardKey.digit5: 6,
    LogicalKeyboardKey.numpad5: 6,
    LogicalKeyboardKey.digit6: 7,
    LogicalKeyboardKey.numpad6: 7,
    LogicalKeyboardKey.digit7: 8,
    LogicalKeyboardKey.numpad7: 8,
    LogicalKeyboardKey.digit8: 9,
    LogicalKeyboardKey.numpad8: 9,
    LogicalKeyboardKey.digit9: 10,
    LogicalKeyboardKey.numpad9: 10,
    LogicalKeyboardKey.numpadMultiply: 11,
    LogicalKeyboardKey.arrowUp: 13,
    LogicalKeyboardKey.arrowDown: 14,
    LogicalKeyboardKey.arrowLeft: 15,
    LogicalKeyboardKey.arrowRight: 16,
    LogicalKeyboardKey.enter: 17,
    LogicalKeyboardKey.numpadEnter: 17,
    LogicalKeyboardKey.space: 17,
    LogicalKeyboardKey.f1: 18,
    LogicalKeyboardKey.keyQ: 18,
    LogicalKeyboardKey.f2: 19,
    LogicalKeyboardKey.keyE: 19,
    LogicalKeyboardKey.escape: 20,
    LogicalKeyboardKey.backspace: 20,
  };

  EngineBridge? _bridge;
  List<GameEntry> _games = const [];
  String? _directory;
  String _status = 'Selecciona la carpeta donde guardas tus juegos JAR.';
  bool _scanning = false;
  GameEntry? _selectedGame;
  int? _handle;
  ui.Image? _frameImage;
  Timer? _frameTimer;
  bool _decodingFrame = false;
  final FocusNode _gameFocus = FocusNode(debugLabel: 'J2ME game controls');
  final Set<LogicalKeyboardKey> _pressedKeys = {};

  @override
  void dispose() {
    _frameTimer?.cancel();
    if (_handle != null) {
      _bridge?.close(_handle!);
    }
    _frameImage?.dispose();
    _gameFocus.dispose();
    super.dispose();
  }

  KeyEventResult _handleKeyboardEvent(FocusNode node, KeyEvent event) {
    var virtualKey = _keyboardMap[event.logicalKey];
    if (virtualKey == null && event.character == '*') virtualKey = 11;
    if (virtualKey == null && event.character == '#') virtualKey = 12;
    if (virtualKey == null || _handle == null) return KeyEventResult.ignored;

    if (event is KeyDownEvent && _pressedKeys.add(event.logicalKey)) {
      _sendKey(virtualKey, true);
    } else if (event is KeyUpEvent && _pressedKeys.remove(event.logicalKey)) {
      _sendKey(virtualKey, false);
    }
    return KeyEventResult.handled;
  }

  void _sendKey(int key, bool pressed) {
    final handle = _handle;
    if (handle == null) return;
    if (_bridge!.key(handle, key, pressed) < 0 && mounted) {
      setState(() => _status = 'El juego rechazó la entrada del control.');
    }
  }

  Future<void> _chooseDirectory() async {
    final directory = await getDirectoryPath(
      confirmButtonText: 'Seleccionar carpeta',
    );
    if (directory == null || !mounted) return;
    await _scanDirectory(directory);
  }

  Future<void> _scanDirectory(String directoryPath) async {
    setState(() {
      _directory = directoryPath;
      _games = const [];
      _scanning = true;
      _status = 'Buscando juegos…';
    });
    try {
      final bridge = _bridge ??= EngineBridge();
      final jarFiles = <File>[];
      await for (final entity in Directory(directoryPath).list(
        recursive: true,
        followLinks: false,
      )) {
        if (entity is File && entity.path.toLowerCase().endsWith('.jar')) {
          jarFiles.add(entity);
        }
      }
      jarFiles.sort((a, b) => a.path.compareTo(b.path));
      final games = <GameEntry>[];
      for (final file in jarFiles) {
        try {
          games.add(bridge.inspectGame(file.path));
        } catch (_) {
          games.add(
            GameEntry(
              path: file.path,
              name: _fileName(file.path),
              isValid: false,
            ),
          );
        }
        await Future<void>.delayed(Duration.zero);
      }
      if (!mounted) return;
      setState(() {
        _games = games;
        _status = games.isEmpty
            ? 'No se encontraron archivos JAR en esta carpeta.'
            : '${games.length} ${games.length == 1 ? 'juego encontrado' : 'juegos encontrados'}';
      });
    } catch (error) {
      if (!mounted) return;
      setState(() => _status = 'No se pudo escanear la carpeta: $error');
    } finally {
      if (mounted) setState(() => _scanning = false);
    }
  }

  Future<void> _play(GameEntry game) async {
    if (!game.isValid) {
      setState(() => _status = '${game.name} no contiene un MIDlet válido.');
      return;
    }
    _frameTimer?.cancel();
    if (_handle != null) {
      _bridge?.close(_handle!);
    }
    try {
      final bridge = _bridge ??= EngineBridge();
      final handle = bridge.open(game.path);
      if (handle == 0) throw StateError('El motor no pudo abrir el JAR.');
      if (bridge.start(handle) < 0) {
        bridge.close(handle);
        throw StateError('El motor no pudo iniciar el MIDlet.');
      }
      setState(() {
        _handle = handle;
        _selectedGame = game;
        _status = 'Ejecutando ${game.name}';
      });
      _gameFocus.requestFocus();
      await _refreshFrame();
      _frameTimer = Timer.periodic(
        const Duration(milliseconds: 50),
        (_) => _refreshFrame(),
      );
    } catch (error) {
      if (mounted) setState(() => _status = 'Error al iniciar: $error');
    }
  }

  Future<void> _refreshFrame() async {
    if (_handle == null || _decodingFrame) return;
    _decodingFrame = true;
    try {
      final pixels = _bridge!.frame(_handle!);
      final completer = Completer<ui.Image>();
      ui.decodeImageFromPixels(
        pixels,
        frameWidth,
        frameHeight,
        ui.PixelFormat.rgba8888,
        completer.complete,
      );
      final nextImage = await completer.future;
      if (!mounted) {
        nextImage.dispose();
        return;
      }
      setState(() {
        _frameImage?.dispose();
        _frameImage = nextImage;
      });
    } catch (error) {
      _frameTimer?.cancel();
      if (mounted) setState(() => _status = 'Error de video: $error');
    } finally {
      _decodingFrame = false;
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.phone_android_rounded),
            SizedBox(width: 10),
            Text('J2ME Revival'),
          ],
        ),
      ),
      body: Focus(
        focusNode: _gameFocus,
        autofocus: true,
        onKeyEvent: _handleKeyboardEvent,
        child: SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 12, 20, 20),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                _LibraryHeader(
                  directory: _directory,
                  status: _status,
                  scanning: _scanning,
                  onChooseDirectory: _chooseDirectory,
                  onRescan: _directory == null
                      ? null
                      : () => _scanDirectory(_directory!),
                ),
                const SizedBox(height: 18),
                Expanded(
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (_selectedGame != null) ...[
                        _EmulatorPanel(
                          game: _selectedGame!,
                          image: _frameImage,
                          onKeyChanged: _sendKey,
                          onRequestFocus: _gameFocus.requestFocus,
                        ),
                        const SizedBox(width: 18),
                      ],
                      Expanded(
                        child: _GameGrid(
                          games: _games,
                          scanning: _scanning,
                          onPlay: _play,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _LibraryHeader extends StatelessWidget {
  const _LibraryHeader({
    required this.directory,
    required this.status,
    required this.scanning,
    required this.onChooseDirectory,
    required this.onRescan,
  });

  final String? directory;
  final String status;
  final bool scanning;
  final VoidCallback onChooseDirectory;
  final VoidCallback? onRescan;

  @override
  Widget build(BuildContext context) {
    return Card(
      margin: EdgeInsets.zero,
      child: Padding(
        padding: const EdgeInsets.all(18),
        child: Row(
          children: [
            Container(
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: Theme.of(context).colorScheme.primaryContainer,
                borderRadius: BorderRadius.circular(14),
              ),
              child: const Icon(Icons.folder_copy_rounded, size: 28),
            ),
            const SizedBox(width: 16),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    directory ?? 'Tu biblioteca de juegos',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                  const SizedBox(height: 4),
                  Text(status, maxLines: 2, overflow: TextOverflow.ellipsis),
                ],
              ),
            ),
            if (scanning)
              const Padding(
                padding: EdgeInsets.symmetric(horizontal: 18),
                child: SizedBox.square(
                  dimension: 24,
                  child: CircularProgressIndicator(strokeWidth: 2.5),
                ),
              ),
            if (onRescan != null)
              IconButton(
                tooltip: 'Volver a escanear',
                onPressed: scanning ? null : onRescan,
                icon: const Icon(Icons.refresh_rounded),
              ),
            const SizedBox(width: 8),
            FilledButton.icon(
              onPressed: scanning ? null : onChooseDirectory,
              icon: const Icon(Icons.folder_open_rounded),
              label: const Text('Elegir carpeta'),
            ),
          ],
        ),
      ),
    );
  }
}

class _GameGrid extends StatelessWidget {
  const _GameGrid({
    required this.games,
    required this.scanning,
    required this.onPlay,
  });

  final List<GameEntry> games;
  final bool scanning;
  final ValueChanged<GameEntry> onPlay;

  @override
  Widget build(BuildContext context) {
    if (games.isEmpty) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              scanning ? Icons.radar_rounded : Icons.sports_esports_rounded,
              size: 84,
              color: Theme.of(context).colorScheme.outline,
            ),
            const SizedBox(height: 14),
            Text(
              scanning ? 'Leyendo tus juegos…' : 'Aún no hay juegos',
              style: Theme.of(context).textTheme.titleLarge,
            ),
          ],
        ),
      );
    }
    return GridView.builder(
      gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
        maxCrossAxisExtent: 190,
        mainAxisExtent: 236,
        mainAxisSpacing: 14,
        crossAxisSpacing: 14,
      ),
      itemCount: games.length,
      itemBuilder: (context, index) {
        final game = games[index];
        return Card(
          clipBehavior: Clip.antiAlias,
          child: InkWell(
            onTap: () => onPlay(game),
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Expanded(child: _GameArtwork(game: game)),
                  const SizedBox(height: 12),
                  Text(
                    game.name,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.titleSmall,
                  ),
                  const SizedBox(height: 3),
                  Text(
                    game.isValid
                        ? [
                            game.vendor,
                            game.version,
                          ].where((value) => value.isNotEmpty).join(' · ')
                        : 'JAR no compatible',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.bodySmall?.copyWith(
                          color: game.isValid
                              ? null
                              : Theme.of(context).colorScheme.error,
                        ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}

class _GameArtwork extends StatelessWidget {
  const _GameArtwork({required this.game});

  final GameEntry game;

  @override
  Widget build(BuildContext context) {
    final fallback = Container(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [
            Theme.of(context).colorScheme.primaryContainer,
            Theme.of(context).colorScheme.secondaryContainer,
          ],
        ),
        borderRadius: BorderRadius.circular(16),
      ),
      child: Icon(
        game.isValid ? Icons.videogame_asset_rounded : Icons.warning_rounded,
        size: 52,
      ),
    );
    if (game.icon == null) return fallback;
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: Colors.black26,
        borderRadius: BorderRadius.circular(16),
      ),
      child: Image.memory(
        game.icon!,
        fit: BoxFit.contain,
        filterQuality: FilterQuality.none,
        errorBuilder: (_, __, ___) => fallback,
      ),
    );
  }
}

class _EmulatorPanel extends StatelessWidget {
  const _EmulatorPanel({
    required this.game,
    required this.image,
    required this.onKeyChanged,
    required this.onRequestFocus,
  });

  final GameEntry game;
  final ui.Image? image;
  final void Function(int key, bool pressed) onKeyChanged;
  final VoidCallback onRequestFocus;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: 330,
      child: Card(
        margin: EdgeInsets.zero,
        child: Padding(
          padding: const EdgeInsets.all(18),
          child: Column(
            children: [
              Text(
                game.name,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: Theme.of(context).textTheme.titleMedium,
              ),
              const SizedBox(height: 16),
              Expanded(
                child: Center(
                  child: AspectRatio(
                    aspectRatio: frameWidth / frameHeight,
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        color: Colors.black,
                        borderRadius: BorderRadius.circular(10),
                        border: Border.all(color: Colors.white12),
                      ),
                      child: image == null
                          ? const Center(child: CircularProgressIndicator())
                          : ClipRRect(
                              borderRadius: BorderRadius.circular(9),
                              child: CustomPaint(
                                painter: _FramePainter(image!),
                                size: const Size(
                                    frameWidth * 1.0, frameHeight * 1.0),
                              ),
                            ),
                    ),
                  ),
                ),
              ),
              const SizedBox(height: 12),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  _J2MEKeyButton(
                    label: 'S1',
                    tooltip: 'Softkey izquierda (F1)',
                    virtualKey: 18,
                    onChanged: onKeyChanged,
                    onFocus: onRequestFocus,
                  ),
                  _J2MEKeyButton(
                    icon: Icons.arrow_drop_up_rounded,
                    tooltip: 'Arriba',
                    virtualKey: 13,
                    onChanged: onKeyChanged,
                    onFocus: onRequestFocus,
                  ),
                  _J2MEKeyButton(
                    icon: Icons.backspace_outlined,
                    tooltip: 'Atrás / borrar (Esc)',
                    virtualKey: 20,
                    onChanged: onKeyChanged,
                    onFocus: onRequestFocus,
                  ),
                  _J2MEKeyButton(
                    label: 'S2',
                    tooltip: 'Softkey derecha (F2)',
                    virtualKey: 19,
                    onChanged: onKeyChanged,
                    onFocus: onRequestFocus,
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  _J2MEKeyButton(
                    icon: Icons.arrow_left_rounded,
                    tooltip: 'Izquierda',
                    virtualKey: 15,
                    onChanged: onKeyChanged,
                    onFocus: onRequestFocus,
                  ),
                  _J2MEKeyButton(
                    icon: Icons.arrow_drop_down_rounded,
                    tooltip: 'Abajo',
                    virtualKey: 14,
                    onChanged: onKeyChanged,
                    onFocus: onRequestFocus,
                  ),
                  _J2MEKeyButton(
                    label: 'OK',
                    tooltip: 'Aceptar (Enter)',
                    virtualKey: 17,
                    emphasized: true,
                    onChanged: onKeyChanged,
                    onFocus: onRequestFocus,
                  ),
                  _J2MEKeyButton(
                    icon: Icons.arrow_right_rounded,
                    tooltip: 'Derecha',
                    virtualKey: 16,
                    onChanged: onKeyChanged,
                    onFocus: onRequestFocus,
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Text(
                'Flechas · Enter · F1/F2 · Esc',
                style: Theme.of(context).textTheme.bodySmall,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _J2MEKeyButton extends StatefulWidget {
  const _J2MEKeyButton({
    this.label,
    this.icon,
    this.tooltip,
    required this.virtualKey,
    required this.onChanged,
    required this.onFocus,
    this.emphasized = false,
  }) : assert(label != null || icon != null);

  final String? label;
  final IconData? icon;
  final String? tooltip;
  final int virtualKey;
  final void Function(int key, bool pressed) onChanged;
  final VoidCallback onFocus;
  final bool emphasized;

  @override
  State<_J2MEKeyButton> createState() => _J2MEKeyButtonState();
}

class _J2MEKeyButtonState extends State<_J2MEKeyButton> {
  bool _pressed = false;

  void _setPressed(bool pressed) {
    if (_pressed == pressed) return;
    setState(() => _pressed = pressed);
    widget.onFocus();
    widget.onChanged(widget.virtualKey, pressed);
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final button = AnimatedContainer(
      duration: const Duration(milliseconds: 70),
      width: 52,
      height: 42,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: _pressed
            ? colors.primary
            : widget.emphasized
                ? colors.primaryContainer
                : colors.surfaceContainerHighest,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: colors.outlineVariant),
      ),
      child: widget.icon == null
          ? Text(
              widget.label!,
              style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 12),
            )
          : Icon(widget.icon, size: 25),
    );
    return Tooltip(
      message: widget.tooltip ?? widget.label ?? '',
      child: Listener(
        behavior: HitTestBehavior.opaque,
        onPointerDown: (_) => _setPressed(true),
        onPointerUp: (_) => _setPressed(false),
        onPointerCancel: (_) => _setPressed(false),
        child: button,
      ),
    );
  }
}

class _FramePainter extends CustomPainter {
  const _FramePainter(this.image);

  final ui.Image image;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.drawImageRect(
      image,
      Rect.fromLTWH(0, 0, image.width.toDouble(), image.height.toDouble()),
      Offset.zero & size,
      Paint()..filterQuality = FilterQuality.none,
    );
  }

  @override
  bool shouldRepaint(_FramePainter oldDelegate) => oldDelegate.image != image;
}

String _fileName(String path) {
  final name = path.replaceAll('\\', '/').split('/').last;
  return name.toLowerCase().endsWith('.jar')
      ? name.substring(0, name.length - 4)
      : name;
}

void main() {
  runApp(
    MaterialApp(
      debugShowCheckedModeBanner: false,
      title: 'J2ME Revival',
      themeMode: ThemeMode.dark,
      darkTheme: ThemeData(
        brightness: Brightness.dark,
        useMaterial3: true,
        colorSchemeSeed: const Color(0xFF8B5CF6),
        scaffoldBackgroundColor: const Color(0xFF0F0E14),
        cardTheme: const CardThemeData(
          color: Color(0xFF1A1822),
          elevation: 0,
        ),
      ),
      home: const GameLibraryPage(),
    ),
  );
}
