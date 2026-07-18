import 'dart:ffi' as ffi;
import 'dart:async';
import 'dart:io' show Platform;
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:ffi/ffi.dart';

const frameWidth = 240;
const frameHeight = 320;

typedef _OpenNative = ffi.Uint64 Function(ffi.Pointer<ffi.Char>);
typedef _OpenDart = int Function(ffi.Pointer<ffi.Char>);
typedef _StartNative = ffi.Int32 Function(ffi.Uint64);
typedef _StartDart = int Function(int);
typedef _FrameNative = ffi.Int32 Function(ffi.Uint64, ffi.Pointer<ffi.Uint8>, ffi.Uint64);
typedef _FrameDart = int Function(int, ffi.Pointer<ffi.Uint8>, int);
typedef _CloseNative = ffi.Int32 Function(ffi.Uint64);
typedef _CloseDart = int Function(int);
typedef _KeyNative = ffi.Int32 Function(ffi.Uint64, ffi.Int32, ffi.Int32);
typedef _KeyDart = int Function(int, int, int);

class EngineBridge {
  late final ffi.DynamicLibrary _library;
  late final _OpenDart _open;
  late final _StartDart _start;
  late final _FrameDart _frame;
  late final _CloseDart _close;
  late final _KeyDart _key;

  EngineBridge() {
    if (!Platform.isLinux && !Platform.isAndroid && !Platform.isIOS) {
      throw UnsupportedError('Platform not supported yet');
    }
    _library = ffi.DynamicLibrary.open('libj2me_ffi.so');
    _open = _library.lookupFunction<_OpenNative, _OpenDart>('J2ME_Open');
    _start = _library.lookupFunction<_StartNative, _StartDart>('J2ME_Start');
    _frame = _library.lookupFunction<_FrameNative, _FrameDart>('J2ME_Frame');
    _close = _library.lookupFunction<_CloseNative, _CloseDart>('J2ME_Close');
    _key = _library.lookupFunction<_KeyNative, _KeyDart>('J2ME_Key');
  }

  int open(String path) {
    final pathPointer = path.toNativeUtf8();
    try {
      return _open(pathPointer.cast());
    } finally {
      calloc.free(pathPointer);
    }
  }

  int start(int handle) => _start(handle);
  int key(int handle, int key, bool pressed) => _key(handle, key, pressed ? 1 : 0);
  int close(int handle) => _close(handle);

  Uint8List frame(int handle) {
    final pointer = calloc<ffi.Uint8>(frameWidth * frameHeight * 4);
    try {
      if (_frame(handle, pointer, frameWidth * frameHeight * 4) < 0) {
        throw StateError('Go engine could not provide a frame');
      }
      return Uint8List.fromList(pointer.asTypedList(frameWidth * frameHeight * 4));
    } finally {
      calloc.free(pointer);
    }
  }
}

class GameSurface extends StatefulWidget {
  const GameSurface({super.key});
  @override State<GameSurface> createState() => _GameSurfaceState();
}

class _GameSurfaceState extends State<GameSurface> {
  EngineBridge? bridge;
  int? handle;
  ui.Image? image;
  String status = 'Motor listo. Importa un JAR para comenzar.';
  final pathController = TextEditingController(text: '../../games jar/diamond_rush.jar');

  @override
  void initState() { super.initState(); }

  @override
  void dispose() { if (handle != null) bridge?.close(handle!); pathController.dispose(); image?.dispose(); super.dispose(); }

  Future<void> _loadPath(String path) async {
    try {
      final nextBridge = bridge ??= EngineBridge();
      final nextHandle = nextBridge.open(path);
      if (nextHandle == 0) throw StateError('Go no pudo abrir el JAR');
      handle = nextHandle;
      nextBridge.start(nextHandle);
      setState(() => status = 'Ejecutando ${path.split('/').last}');
      await _refresh();
    } catch (error) { setState(() => status = 'Error: $error'); }
  }

  Future<void> _refresh() async {
    if (handle == null) return;
    final pixels = bridge!.frame(handle!);
    final completer = Completer<ui.Image>();
    ui.decodeImageFromPixels(pixels, frameWidth, frameHeight, ui.PixelFormat.rgba8888, completer.complete);
    final next = await completer.future;
    if (!mounted) { next.dispose(); return; }
    setState(() { image?.dispose(); image = next; });
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('J2ME Revival')),
    body: Column(children: [
      Expanded(child: Center(child: image == null ? const Icon(Icons.gamepad, size: 96) : CustomPaint(painter: _FramePainter(image!), size: const Size(240.0, 320.0)))),
      Text(status),
      Padding(padding: const EdgeInsets.symmetric(horizontal: 12), child: TextField(controller: pathController, decoration: const InputDecoration(labelText: 'Ruta del JAR'))),
      Padding(padding: const EdgeInsets.all(12), child: Wrap(spacing: 8, children: [
        FilledButton(onPressed: () => _loadPath(pathController.text), child: const Text('Cargar JAR')),
        OutlinedButton(onPressed: _refresh, child: const Text('Actualizar frame')),
      ])),
    ]),
  );
}

class _FramePainter extends CustomPainter {
  final ui.Image image;
  _FramePainter(this.image);
  @override void paint(Canvas canvas, Size size) => canvas.drawImageRect(image, Rect.fromLTWH(0, 0, image.width.toDouble(), image.height.toDouble()), Offset.zero & size, Paint()..filterQuality = FilterQuality.none);
  @override bool shouldRepaint(_FramePainter oldDelegate) => oldDelegate.image != image;
}

void main() => runApp(MaterialApp(theme: ThemeData.dark(useMaterial3: true), home: const GameSurface()));
