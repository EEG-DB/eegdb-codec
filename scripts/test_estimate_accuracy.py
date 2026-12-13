import unittest

from estimate_accuracy import Decisions, Errors


class EstimateTests(unittest.TestCase):
    def test_weighted_error_and_percentile(self):
        errors = Errors()
        errors.add({"Estimated": 20, "Actual": 10})
        errors.add({"Estimated": 80, "Actual": 90})
        result = errors.report()
        self.assertEqual(result["wape_pct"], 20)
        self.assertEqual(result["bias_pct"], 0)
        self.assertEqual(result["p95_pct"], 100)

    def test_estimate_order_is_independent_of_trial_order(self):
        decisions = Decisions()
        decisions.add(dict(Selected="b", PlanNS=10, CompetitionNS=90, Candidates=[
            dict(Family="a", Estimated=10, Actual=120, Attempt=2),
            dict(Family="b", Estimated=20, Actual=100, Attempt=1),
            dict(Family="c", Estimated=30, Actual=100, Attempt=0),
        ]))
        result = decisions.report()
        self.assertEqual(result["top1_pct"], 0)
        self.assertEqual(result["top2_pct"], 100)
        self.assertEqual(result["selected_loss_pct"], 0)
        self.assertEqual(result["first_loss_pct"], 20)
        self.assertEqual(result["extra_attempts"], 1)
        self.assertEqual(result["no_gain"], 1)
        self.assertEqual(result["plan_time_pct"], 10)
