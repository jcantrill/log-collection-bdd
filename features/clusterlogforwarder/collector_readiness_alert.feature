@release-6.6 @LOG-7717
Feature: Collector Readiness Alert
  As a user of ClusterLogForwarder
  I want to be alerted when the log collector is not ready
  So that I can identify and remediate configuration issues

  Background:
    Given a running OpenShift cluster
    And the cluster-logging-operator is deployed
    And Prometheus monitoring is available

  @alert @invalid-pipeline
  Scenario: Alert is triggered when ClusterLogForwarder has invalid pipeline configuration
    Given a ClusterLogForwarder with a pipeline referencing a non-existent output
    When I create the ClusterLogForwarder
    Then the ClusterLogForwarderNotReady alert should be triggered within 2 minutes
    And the ClusterLogForwarderNotReady alert should include component labels "resource_name,resource_namespace"

  @metrics @ready-false @LOG-7718
  Scenario: Collector exposes log_forwarder_ready metric when ClusterLogForwarder is not ready
    Given a ClusterLogForwarder with a pipeline referencing a non-existent output
    When I create the ClusterLogForwarder
    Then the log_forwarder_ready metric with status="False" should equal 1
    And the log_forwarder_ready metric with status="True" should equal 0
    And the log_forwarder_ready metric with status="Unknown" should equal 0
    And the log_forwarder_ready metric should have label resource_name matching the ClusterLogForwarder name
    And the log_forwarder_ready metric should have label resource_namespace matching the ClusterLogForwarder namespace

  @metrics @ready-true @LOG-7718
  Scenario: Collector exposes log_forwarder_ready metric when ClusterLogForwarder is ready
    Given a ClusterLogForwarder
    And an Http Receiver is deployed
    When I create the ClusterLogForwarder
    Then the log_forwarder_ready metric with status="True" should equal 1
    And the log_forwarder_ready metric with status="False" should equal 0
    And the log_forwarder_ready metric with status="Unknown" should equal 0
    And the log_forwarder_ready metric should have label resource_name matching the ClusterLogForwarder name
    And the log_forwarder_ready metric should have label resource_namespace matching the ClusterLogForwarder namespace
