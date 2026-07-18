import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/material.dart';
import 'package:j2me_revival/main.dart';

void main() {
  late Directory configDirectory;

  setUp(
      () => configDirectory = Directory.systemTemp.createTempSync('j2me-ui-'));
  tearDown(() => configDirectory.deleteSync(recursive: true));

  testWidgets('shows the empty game library', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: GameLibraryPage(configDirectory: configDirectory.path),
    ));
    expect(
      find.text('Selecciona la carpeta donde guardas tus juegos JAR.'),
      findsOneWidget,
    );
    expect(find.text('Elegir carpeta'), findsOneWidget);
    expect(find.text('Aún no hay juegos'), findsOneWidget);
  });

  testWidgets('separates library, emulator and configurable controls',
      (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: GameLibraryPage(configDirectory: configDirectory.path),
    ));

    await tester.tap(find.text('Controles'));
    await tester.pumpAndSettle();

    expect(find.text('Asignación del teclado'), findsOneWidget);
    expect(find.text('Aceptar / disparar'), findsOneWidget);
    expect(find.text('Restaurar'), findsOneWidget);
  });

  testWidgets('uses bottom navigation in a compact window', (tester) async {
    tester.view.physicalSize = const Size(600, 700);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(MaterialApp(
      home: GameLibraryPage(configDirectory: configDirectory.path),
    ));
    expect(find.byType(NavigationBar), findsOneWidget);
    expect(find.byType(NavigationRail), findsNothing);
  });

  test('round-trips cached game metadata and artwork', () {
    final game = GameEntry(
      path: '/games/prince.jar',
      name: 'Prince of Persia',
      vendor: 'Gameloft SA',
      icon: Uint8List.fromList(<int>[1, 2, 3]),
      screenWidth: 640,
      screenHeight: 360,
      sourceSize: 1234,
      modifiedMillis: 5678,
    );

    final restored = GameEntry.fromJson(
      jsonDecode(jsonEncode(game.toJson())) as Map<String, dynamic>,
    );
    expect(restored.name, game.name);
    expect(restored.icon, game.icon);
    expect(restored.screenWidth, 640);
    expect(restored.screenHeight, 360);
    expect(restored.sourceSize, 1234);
  });

  test('migrates cached games with an explicit display profile', () {
    final restored = GameEntry.fromJson({
      'path': '/games/Age of Empires [480x800].jar',
      'name': 'Age of Empires',
      'screenWidth': 240,
      'screenHeight': 320,
    });
    expect((restored.screenWidth, restored.screenHeight), (480, 800));
  });

  testWidgets('restores the saved library without selecting it again',
      (tester) async {
    final gamesDirectory = Directory('${configDirectory.path}/games')
      ..createSync();
    final jar = File('${gamesDirectory.path}/bounce.jar')
      ..writeAsBytesSync([0]);
    final stat = jar.statSync();
    final cached = GameEntry(
      path: jar.path,
      name: 'Bounce Tales',
      vendor: 'Nokia',
      sourceSize: stat.size,
      modifiedMillis: stat.modified.millisecondsSinceEpoch,
    );
    File('${configDirectory.path}/library.json').writeAsStringSync(jsonEncode({
      'directory': gamesDirectory.path,
      'games': [cached.toJson()],
    }));

    await tester.pumpWidget(MaterialApp(
      home: GameLibraryPage(configDirectory: configDirectory.path),
    ));
    await tester.runAsync(
      () => Future<void>.delayed(const Duration(milliseconds: 50)),
    );
    await tester.pumpAndSettle();

    final visibleText = tester
        .widgetList<Text>(find.byType(Text))
        .map((widget) => widget.data)
        .whereType<String>()
        .join(' | ');
    expect(find.text('Bounce Tales'), findsOneWidget, reason: visibleText);
    expect(find.text('1 juego restaurado'), findsOneWidget);
    expect(find.text(gamesDirectory.path), findsOneWidget);
  });
}
