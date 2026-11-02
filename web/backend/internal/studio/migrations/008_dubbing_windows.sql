-- Additive only: existing v1 jobs retain their original three-phase recipe.
ALTER TABLE dubbing_units DROP CONSTRAINT dubbing_units_phase_check;
ALTER TABLE dubbing_units ADD CONSTRAINT dubbing_units_phase_check
 CHECK (phase IN ('synthesize','align','extract','render','assemble'));
