import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/material.dart';
import 'package:j2me_revival/main.dart';

void main() {
  testWidgets('shows the empty game library', (tester) async {
    await tester.pumpWidget(const MaterialApp(home: GameLibraryPage()));
    expect(
      find.text('Selecciona la carpeta donde guardas tus juegos JAR.'),
      findsOneWidget,
    );
    expect(find.text('Elegir carpeta'), findsOneWidget);
    expect(find.text('Aún no hay juegos'), findsOneWidget);
  });
}
