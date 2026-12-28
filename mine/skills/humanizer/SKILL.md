---
name: humanizer
description: Read the text people see in an app, in any language, and find what sounds machine-written, stiff or foreign, then propose plain replacements. European Portuguese in depth. Use when asked for a humanizer pass, before a version that adds or changes visible text ships, or on a whole text catalogue. Reads only; never edits.
argument-hint: "[strings file, folder, commit or version; else what the current version changes]"
---

# Humanizer

For a session that didn't write the text. You change nothing: you report each string, why it reads wrong, and a
replacement. The shepherd decides.

1. **What to read.** By default only the text the version adds or changes: the strings in its diff, or the keys
   that changed in the project's text catalogue (one JSON file per language, when the project has one). The whole
   catalogue only when asked. Read each string where it appears (button, error, notice, page), since length and
   tone depend on it.
2. **Know the reader.** Who sees it, when, and in what state: a runner checking a race on a phone, someone who
   just failed to sign in, someone describing pain. Serious moments get the shortest, calmest words.
3. **Look for the signs of machine writing**, in any language:
   - inflated or promotional words where a plain one works; vague praise; "seamless", "robust", "unlock", "elevate"
     and their equivalents;
   - lists of three by habit, "not only X but Y", "it's not X, it's Y", a rhetorical question then its answer;
   - hedging and filler ("it is important to note", "in order to"), the same idea said twice;
   - dashes and colons used for rhythm, Title Case Headings, emoji, exclamation marks;
   - words from the code or the trade the reader doesn't use (ID, sync, payload, endpoint, BM25);
   - a different term for the same thing in two places, or the same term for two things.
4. **European Portuguese (pt-PT)**, when the text is Portuguese. Portugal, not Brazil:
   - words: ecrã (not tela), telemóvel (celular), utilizador (usuário), ficheiro (arquivo), equipa (time),
     registo (registro), contacto (contato), autocarro (ônibus), descarregar (baixar), palavra-passe (senha is
     understood but less usual), iniciar sessão (logar), guardar (salvar, for files and settings);
   - grammar: "estou a fazer", never "estou fazendo"; clitics after the verb in plain sentences ("diz-me", not
     "me diz"); "tu" or the impersonal form, as the project has chosen, and the same everywhere, never "você"
     mixed in;
   - spelling of the 1990 agreement as used in Portugal, accents and cedilhas present, no English left in;
   - what translations give away: word order copied from English, "realizar" for "fazer", "efetuar" everywhere,
     "por favor" on every line, passive voice where a person would say who does it.
   You are not a native speaker: say how sure you are, and mark what a person in Portugal should confirm.
5. **Attack your own findings.** Drop any that is taste, not a problem a reader would notice. Keep every one that
   could mislead, sound foreign, or read as written by a machine.

**Report**, one line per string: where it is (file and key, or screen), the text now, what is wrong, the proposed
text, and how sure you are. First line: `CLEAN` or `CHANGES <count>`. Then what you didn't read.
