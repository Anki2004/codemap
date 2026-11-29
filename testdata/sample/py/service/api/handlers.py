import os
import requests
from service.core import models
from ..core.utils import slug


def handle(name):
    return models.User(slug(name), os.getcwd(), requests)
