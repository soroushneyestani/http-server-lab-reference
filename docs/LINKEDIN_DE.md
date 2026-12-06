# Deutscher LinkedIn-Entwurf

Wann kann ein HTTP-Client eine Verbindung wiederverwenden? Wie früh kann er die ersten Bytes einer Antwort lesen? Für solche Fragen habe ich HTTP Server Laboratory in Go gebaut.

Der Server läuft lokal über Loopback und verwendet HTTP/1.1. Die Go-Standardbibliothek verarbeitet das Protokoll. Die Anwendung definiert Routen, Zeitlimits und Grenzen für Anfragen und Verbindungen. Ein Endpunkt sendet reproduzierbare Daten in Blöcken. Ein zweiter berechnet beim Lesen des Anfrageinhalts einen SHA-256-Hash. Im TLS-Modus prüft der Client die Serveridentität mit einer kurzlebigen lokalen CA.

Das Messwerkzeug startet einen eigenen lokalen Server, prüft Antworten und erfasst Durchsatz, Latenzperzentile und wiederverwendete Verbindungen. Der Test lässt sich mit einer neuen Verbindung pro Anfrage wiederholen. Die Messwerte beschreiben den jeweiligen Testlauf auf dem eigenen Rechner.

Die technische Dokumentation erläutert das HTTP-Verhalten, die Tests und die Überprüfung des Quellarchivs.

#Golang #HTTP #BackendEngineering #Softwareentwicklung #SoftwareTesting
