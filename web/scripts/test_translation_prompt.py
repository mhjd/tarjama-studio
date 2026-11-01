import unittest
from sync_translation_prompt import SOURCE, TARGET, REPLACEMENTS, render

class DesktopTranslationParity(unittest.TestCase):
    def test_all_business_lines_are_preserved(self):
        source = SOURCE.read_text()
        server = render(source)
        body = source.split('Format de sortie attendu:\n')[0]
        for line in body.splitlines():
            if line and line not in REPLACEMENTS and line != '{{project_instructions_block}}':
                self.assertIn(line, server)
        self.assertEqual(server, TARGET.read_text())
        self.assertNotIn('{{', server)
        self.assertNotIn('document Markdown final', server)

    def test_changed_format_requires_explicit_review(self):
        source = SOURCE.read_text().replace('- Ne fusionne pas et ne divise pas les blocs.', '- Nouveau format inattendu.')
        with self.assertRaises(ValueError):
            render(source)

if __name__ == '__main__':
    unittest.main()

class ReligiousFormulaContract(unittest.TestCase):
    def test_familiarity_explanation_and_respect_constraints_reach_server(self):
        # Structural contract only: not a claim about an LLM's linguistic choices.
        source=SOURCE.read_text()
        server=render(source)
        block=source.split('Formules usuelles en contexte islamique:\n',1)[1].split('\nContraintes impératives:',1)[0]
        self.assertIn(block,server)
        for expression in ('السلام عليكم','بارك الله فيك','الصبر','(ra)','ﷺ'):
            self.assertIn(expression,block)
        self.assertIn("n'ajoute jamais",block)
        self.assertIn("Ne translittère pas systématiquement",block)
