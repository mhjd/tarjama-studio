import copy
import unittest
import review_publication_20261116 as r

class RecipeTests(unittest.TestCase):
    def setUp(self):
        self.current={'version':1,'services':{s:{'enabled':True,'image':'old-'+s} for s in r.SERVICES}}
        self.current['services']['egress']['image']=r.EGRESS
        self.candidate=copy.deepcopy(self.current)
        self.web='preview.local/web@sha256:'+'1'*64;self.worker='preview.local/worker@sha256:'+'2'*64
        self.candidate['services']['web']['image']=self.web;self.candidate['services']['worker']['image']=self.worker
        self.proof={'active_revision':r.REVISION,'active_recipe_sha256':'a'*64,'public_download_profile_docker_id':r.DOWNLOAD}
    def check(self):return r.review(self.current,self.candidate,self.proof,self.web,self.worker,'a'*64)
    def test_image_only(self):self.assertFalse(self.check()['activation'])
    def test_download_profile_is_not_egress_service(self):
        self.candidate['services']['egress']['image']=r.DOWNLOAD
        with self.assertRaises(ValueError):self.check()
    def test_revision_snapshot_and_profile_proof(self):
        for key in self.proof:
            with self.subTest(key=key):
                old=self.proof[key];self.proof[key]='wrong'
                with self.assertRaises(ValueError):self.check()
                self.proof[key]=old
    def test_no_seventh_service_and_no_activation(self):
        self.candidate['services']['dub']={'enabled':True}
        with self.assertRaises(ValueError):self.check()
        del self.candidate['services']['dub']
        self.candidate['services']['web']['env']={'TARJAMA_DUBBING_RELEASE_ENABLED':'1'}
        with self.assertRaises(ValueError):self.check()
    def test_preserve_mounts_resources_and_other_fields(self):
        for key,value in [('volumes',[{'name':'changed'}]),('resources',{'memory':'2Gi'}),('env',{'PUBLIC_ORIGIN':'changed'})]:
            with self.subTest(key=key):
                self.candidate['services']['web'][key]=value
                with self.assertRaises(ValueError):self.check()
                del self.candidate['services']['web'][key]
    def test_mutable_candidate_tag_refused(self):
        with self.assertRaises(ValueError):r.review(self.current,self.candidate,self.proof,'web:latest',self.worker,'a'*64)

if __name__=='__main__':unittest.main()
