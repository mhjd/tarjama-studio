import copy,unittest
from verify_external import validate_request
class Contract(unittest.TestCase):
 def fixture(self):
  a={'size':100,'sha256':'a'*64,'duration_ms':3600000,'width':1920,'height':1080,'fully_decoded':False}
  return {'version':1,'run_id':'b'*32,'original_name':'c'*32+'.mp4','dubbed_name':'d'*32+'.mp4','artifacts':{'original_subtitled':a,'french_dubbed':dict(a)}}
 def test_valid(self):validate_request(self.fixture())
 def test_paths(self):
  for n in ['../library/x.mp4','/etc/passwd','a.mp4','c'*32+'.mp4/../x']:
   r=self.fixture();r['original_name']=n
   with self.assertRaises(ValueError):validate_request(r)
 def test_no_fake_decode(self):
  r=self.fixture();r['artifacts']['french_dubbed']['fully_decoded']=True
  with self.assertRaises(ValueError):validate_request(r)
 def test_quota(self):
  r=self.fixture();r['artifacts']['french_dubbed']['size']=2**30+1
  with self.assertRaises(ValueError):validate_request(r)
if __name__=='__main__':unittest.main()
