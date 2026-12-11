"""Check the rendered base keeps its internal service without exposing NodePorts."""

import subprocess
from pathlib import Path

import yaml


ROOT = Path(__file__).resolve().parents[1]
EXPECTED_PORTS = [
    {"name": "http", "port": 8081, "targetPort": "http", "protocol": "TCP"}
]


def rendered_documents():
    output = subprocess.check_output(
        ["kubectl", "kustomize", "k8s/base"], cwd=ROOT, text=True
    )
    return [document for document in yaml.safe_load_all(output) if document]


def contains_node_port(value):
    if isinstance(value, dict):
        return "nodePort" in value or any(contains_node_port(v) for v in value.values())
    if isinstance(value, list):
        return any(contains_node_port(v) for v in value)
    return False


def test_no_nodeport():
    for document in rendered_documents():
        assert document.get("spec", {}).get("type") != "NodePort"
        assert not contains_node_port(document)


def test_clusterip_service_remains():
    services = [
        document for document in rendered_documents()
        if document.get("kind") == "Service"
        and document.get("metadata", {}).get("name") == "order-service"
    ]
    assert len(services) == 1
    assert services[0]["spec"].get("type", "ClusterIP") == "ClusterIP"
    assert services[0]["spec"]["ports"] == EXPECTED_PORTS
