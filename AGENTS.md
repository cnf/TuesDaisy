# Working on Tuesdaisy

- Before a commit, run `devenv shell --no-tui -- code-check` once and report the result. Not
  after every change: while working, run only the tests of the packages you touched.
- It holds functions to a complexity of 15. Older ones above that have a ceiling in
  `complexity.json` and may not get worse. It also checks the import rules in
  `pitlord.json`.
- If it fails, fix the code. Do not loosen a rule, raise a ceiling or add an entry
  without asking. Lowering or removing a ceiling after a cleanup is fine.
- It also checks the docs: links, and that `docs/api.md` and `docs/configuration.md` list
  every route and variable. Update the docs in the same branch as the code.
